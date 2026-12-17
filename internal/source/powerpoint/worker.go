package powerpoint

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"time"

	"github.com/KurenNagata/slide-remote/internal/source"
)

const (
	defaultAppName      = "PowerPoint"
	defaultInterval     = 300 * time.Millisecond
	defaultIdleInterval = time.Second
	defaultTimeout      = 3 * time.Second
)

// Backend は PowerPoint との実際の通信を抽象化するインターフェース。
type Backend interface {
	Init() error
	Close()
	Snapshot() (source.State, error)
	Next() error
	Prev() error
}

// ErrKeep は Snapshot が直前の状態を保つべきことを示すエラー。
var ErrKeep = errors.New("keep previous state")

var (
	errSourceClosed = errors.New("PowerPoint 連携は終了しています")
	errInitFailed   = errors.New("PowerPoint 連携の初期化に失敗しました")
)

// Options は Source の動作設定を表す。
type Options struct {
	Interval     time.Duration
	IdleInterval time.Duration
	Timeout      time.Duration
}

type commandKind int

const (
	cmdNext commandKind = iota
	cmdPrev
)

type command struct {
	kind  commandKind
	ctx   context.Context
	reply chan error
}

// Source は PowerPoint の状態を監視し、操作を行う source.Source 実装。
type Source struct {
	backend      Backend
	interval     time.Duration
	idleInterval time.Duration
	timeout      time.Duration

	mu      sync.RWMutex
	state   source.State
	subs    map[int]chan source.State
	nextID  int
	initErr error

	cmdCh    chan command
	stopCh   chan struct{}
	doneCh   chan struct{}
	stopOnce sync.Once
}

var _ source.Source = (*Source)(nil)

// New は Backend を専用 goroutine で駆動する Source を作成する。
func New(b Backend, o Options) *Source {
	interval := o.Interval
	if interval <= 0 {
		interval = defaultInterval
	}
	idleInterval := o.IdleInterval
	if idleInterval <= 0 {
		idleInterval = max(defaultIdleInterval, interval)
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}

	s := &Source{
		backend:      b,
		interval:     interval,
		idleInterval: idleInterval,
		timeout:      timeout,
		state:        source.State{App: defaultAppName},
		subs:         make(map[int]chan source.State),
		cmdCh:        make(chan command),
		stopCh:       make(chan struct{}),
		doneCh:       make(chan struct{}),
	}

	initDone := make(chan struct{})
	go s.run(initDone)
	<-initDone
	return s
}

func (s *Source) run(initDone chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.doneCh)

	if err := s.backend.Init(); err != nil {
		s.mu.Lock()
		s.initErr = err
		s.mu.Unlock()
		close(initDone)
		return
	}
	close(initDone)
	defer s.backend.Close()

	select {
	case <-s.stopCh:
		return
	default:
		s.poll()
	}

	curInterval := s.currentInterval()
	timer := time.NewTimer(curInterval)
	defer timer.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		default:
		}

		select {
		case <-s.stopCh:
			return
		case cmd := <-s.cmdCh:
			s.handleCommand(cmd)
			nextInterval := s.currentInterval()
			if nextInterval != curInterval {
				curInterval = nextInterval
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(curInterval)
			}
		case <-timer.C:
			s.poll()
			curInterval = s.currentInterval()
			timer.Reset(curInterval)
		}
	}
}

func (s *Source) currentInterval() time.Duration {
	if s.State().Page > 0 {
		return s.interval
	}
	return s.idleInterval
}

func (s *Source) handleCommand(cmd command) {
	if err := cmd.ctx.Err(); err != nil {
		cmd.reply <- err
		return
	}

	var err error
	switch cmd.kind {
	case cmdNext:
		err = s.backend.Next()
	case cmdPrev:
		err = s.backend.Prev()
	}
	if err == nil {
		s.poll()
	}
	cmd.reply <- err
}

func (s *Source) poll() {
	st, err := s.backend.Snapshot()
	if err != nil {
		if errors.Is(err, ErrKeep) {
			return
		}
		s.setState(source.State{App: defaultAppName})
		return
	}
	s.setState(st)
}

func (s *Source) setState(st source.State) {
	s.mu.Lock()
	if s.state == st {
		s.mu.Unlock()
		return
	}
	s.state = st
	for _, ch := range s.subs {
		select {
		case <-ch:
		default:
		}
		ch <- st
	}
	s.mu.Unlock()
}

// State は最新のキャッシュ済み状態を返す。
func (s *Source) State() source.State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

// Next はスライドを1つ進める。
func (s *Source) Next(ctx context.Context) error {
	return s.sendCommand(ctx, cmdNext)
}

// Prev はスライドを1つ戻す。
func (s *Source) Prev(ctx context.Context) error {
	return s.sendCommand(ctx, cmdPrev)
}

func (s *Source) sendCommand(ctx context.Context, kind commandKind) error {
	s.mu.RLock()
	initErr := s.initErr
	s.mu.RUnlock()
	if initErr != nil {
		return errInitFailed
	}

	cmdCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	select {
	case <-s.doneCh:
		return errSourceClosed
	case <-cmdCtx.Done():
		return cmdCtx.Err()
	default:
	}

	cmd := command{
		kind:  kind,
		ctx:   cmdCtx,
		reply: make(chan error, 1),
	}

	select {
	case s.cmdCh <- cmd:
	case <-s.doneCh:
		return errSourceClosed
	case <-cmdCtx.Done():
		return cmdCtx.Err()
	}

	select {
	case err := <-cmd.reply:
		return err
	case <-s.doneCh:
		return errSourceClosed
	case <-cmdCtx.Done():
		return cmdCtx.Err()
	}
}

// Subscribe は状態変化を受け取るチャネルと解除関数を返す。
func (s *Source) Subscribe() (<-chan source.State, func()) {
	s.mu.Lock()
	id := s.nextID
	s.nextID++
	ch := make(chan source.State, 1)
	s.subs[id] = ch
	s.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.subs, id)
			s.mu.Unlock()
		})
	}
}

// Close はワーカーを停止し、Backend を終了する。
func (s *Source) Close() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
	// PowerPoint が固まって呼び出しが戻らなくても、終了は止めない。
	select {
	case <-s.doneCh:
	case <-time.After(s.timeout):
	}
}
