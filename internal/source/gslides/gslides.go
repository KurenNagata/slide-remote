package gslides

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/KurenNagata/slide-remote/internal/source"
)

const (
	appName      = "Google スライド"
	defaultGrace = 5 * time.Second
)

// Options は Google スライドソースの設定を表す。
type Options struct {
	Grace time.Duration
}

// Source は Chrome 拡張から届く Google スライドの状態を扱う source.Source 実装。
type Source struct {
	grace time.Duration

	mu         sync.Mutex
	closed     bool
	state      source.State
	connID     uint64
	send       func(cmd string) error
	graceGen   uint64
	graceTimer *time.Timer
	subs       map[int]chan source.State
	nextSubID  int
}

var _ source.Source = (*Source)(nil)

// New は Google スライド用の Source を生成する。
func New(o Options) *Source {
	grace := o.Grace
	if grace <= 0 {
		grace = defaultGrace
	}
	return &Source{
		grace: grace,
		state: source.State{App: appName},
		subs:  make(map[int]chan source.State),
	}
}

// Close はタイマーなどのリソースを解放する。
func (s *Source) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	s.send = nil
	s.cancelGraceLocked()
}

// Attach は拡張機能の接続を登録し、状態更新・終了・切断用のコールバックを返す。
func (s *Source) Attach(send func(cmd string) error) (update func(source.State), gone func(), detach func()) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return func(source.State) {}, func() {}, func() {}
	}
	s.connID++
	myID := s.connID
	s.send = send
	if s.graceTimer != nil {
		s.startGraceLocked()
	}
	s.mu.Unlock()

	update = func(st source.State) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed || s.connID != myID {
			return
		}
		s.cancelGraceLocked()
		st.App = appName
		s.setStateLocked(st)
	}

	gone = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed || s.connID != myID {
			return
		}
		s.cancelGraceLocked()
		s.setStateLocked(source.State{App: appName})
	}

	detach = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed || s.connID != myID {
			return
		}
		s.send = nil
		s.startGraceLocked()
	}

	return update, gone, detach
}

func (s *Source) startGraceLocked() {
	s.cancelGraceLocked()
	gen := s.graceGen
	s.graceTimer = time.AfterFunc(s.grace, func() {
		s.onGraceExpired(gen)
	})
}

func (s *Source) cancelGraceLocked() {
	s.graceGen++
	if s.graceTimer != nil {
		s.graceTimer.Stop()
		s.graceTimer = nil
	}
}

func (s *Source) onGraceExpired(gen uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.graceGen != gen {
		return
	}
	s.graceTimer = nil
	s.setStateLocked(source.State{App: appName})
}

func (s *Source) setStateLocked(st source.State) {
	if s.state == st {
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
}

// State は現在のスライド状態を返す。
func (s *Source) State() source.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Next は接続中の拡張へ次のスライド命令を送る。
func (s *Source) Next(ctx context.Context) error {
	return s.sendCommand(ctx, "next")
}

// Prev は接続中の拡張へ前のスライド命令を送る。
func (s *Source) Prev(ctx context.Context) error {
	return s.sendCommand(ctx, "prev")
}

func (s *Source) sendCommand(ctx context.Context, cmd string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	send := s.send
	s.mu.Unlock()
	if send == nil {
		return errors.New("Google スライドに接続されていません")
	}
	return send(cmd)
}

// Subscribe は状態変化を受け取るチャネルと解除関数を返す。
func (s *Source) Subscribe() (<-chan source.State, func()) {
	s.mu.Lock()
	id := s.nextSubID
	s.nextSubID++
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
