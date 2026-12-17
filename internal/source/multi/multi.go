package multi

import (
	"context"
	"sync"

	"github.com/KurenNagata/slide-remote/internal/source"
)

type entry struct {
	src       source.Source
	state     source.State
	activeSeq uint64
	unsub     func()
}

// Source は複数の source.Source をまとめて、発表中のものを自動選択する。
type Source struct {
	entries []entry

	mu        sync.Mutex
	seq       uint64
	lastState source.State
	subs      map[int]chan source.State
	nextSubID int

	done      chan struct{}
	wg        sync.WaitGroup
	closeOnce sync.Once
}

var _ source.Source = (*Source)(nil)

// New は複数の Source をまとめる Source を生成する。
func New(sources ...source.Source) *Source {
	s := &Source{
		subs: make(map[int]chan source.State),
		done: make(chan struct{}),
	}

	type subInfo struct {
		idx int
		ch  <-chan source.State
	}
	var subs []subInfo

	for _, src := range sources {
		if src == nil {
			continue
		}
		ch, unsub := src.Subscribe()
		st := src.State()
		var activeSeq uint64
		if st.Page > 0 {
			s.seq++
			activeSeq = s.seq
		}
		idx := len(s.entries)
		s.entries = append(s.entries, entry{
			src:       src,
			state:     st,
			activeSeq: activeSeq,
			unsub:     unsub,
		})
		subs = append(subs, subInfo{idx: idx, ch: ch})
	}

	_, s.lastState = s.selectedLocked()

	for _, info := range subs {
		s.wg.Add(1)
		go func(idx int, ch <-chan source.State) {
			defer s.wg.Done()
			for {
				select {
				case <-s.done:
					return
				case _, ok := <-ch:
					if !ok {
						return
					}
					s.onUpdate(idx)
				}
			}
		}(info.idx, info.ch)
	}

	return s
}

func (s *Source) onUpdate(idx int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.entries[idx].src.State()
	s.updateEntryLocked(idx, st)
	_, cur := s.selectedLocked()
	if cur == s.lastState {
		return
	}
	s.lastState = cur
	for _, ch := range s.subs {
		select {
		case <-ch:
		default:
		}
		ch <- cur
	}
}

func (s *Source) updateEntryLocked(idx int, st source.State) {
	e := &s.entries[idx]
	wasActive := e.activeSeq > 0
	isActive := st.Page > 0
	e.state = st
	if !wasActive && isActive {
		s.seq++
		e.activeSeq = s.seq
	} else if wasActive && !isActive {
		e.activeSeq = 0
	}
}

func (s *Source) selectedLocked() (int, source.State) {
	bestIdx := -1
	var bestSeq uint64
	for i := range s.entries {
		if s.entries[i].activeSeq > bestSeq {
			bestSeq = s.entries[i].activeSeq
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return -1, source.State{}
	}
	return bestIdx, s.entries[bestIdx].state
}

// Close は配下の Source に対する購読を停止する。元の Source 自体は閉じない。
func (s *Source) Close() {
	s.closeOnce.Do(func() {
		for i := range s.entries {
			if s.entries[i].unsub != nil {
				s.entries[i].unsub()
			}
		}
		close(s.done)
		s.wg.Wait()
	})
}

// State は選択中の Source の最新状態を返す。どれも発表中でなければ State{} を返す。
func (s *Source) State() source.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		st := s.entries[i].src.State()
		s.updateEntryLocked(i, st)
	}
	_, cur := s.selectedLocked()
	return cur
}

// Next は選択中の Source へ次のスライド命令を送る。選択中がなければ nil を返す。
func (s *Source) Next(ctx context.Context) error {
	target := s.activeSource()
	if target == nil {
		return nil
	}
	return target.Next(ctx)
}

// Prev は選択中の Source へ前のスライド命令を送る。選択中がなければ nil を返す。
func (s *Source) Prev(ctx context.Context) error {
	target := s.activeSource()
	if target == nil {
		return nil
	}
	return target.Prev(ctx)
}

func (s *Source) activeSource() source.Source {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, _ := s.selectedLocked()
	if idx < 0 {
		return nil
	}
	return s.entries[idx].src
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
