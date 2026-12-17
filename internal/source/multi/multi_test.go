package multi_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/KurenNagata/slide-remote/internal/source"
	"github.com/KurenNagata/slide-remote/internal/source/multi"
)

type stubSource struct {
	mu        sync.Mutex
	state     source.State
	subs      map[int]chan source.State
	nextID    int
	nextCalls int
	prevCalls int
	nextErr   error
	prevErr   error
	closed    bool
}

func newStubSource(initial source.State) *stubSource {
	return &stubSource{
		state: initial,
		subs:  make(map[int]chan source.State),
	}
}

func (s *stubSource) State() source.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *stubSource) Next(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextCalls++
	return s.nextErr
}

func (s *stubSource) Prev(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prevCalls++
	return s.prevErr
}

func (s *stubSource) Subscribe() (<-chan source.State, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.nextID
	s.nextID++
	ch := make(chan source.State, 1)
	s.subs[id] = ch

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.subs, id)
			s.mu.Unlock()
		})
	}
}

func (s *stubSource) SetState(st source.State) {
	s.mu.Lock()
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

// SetStateSilent は購読通知を送らずに内部状態だけを更新する。
func (s *stubSource) SetStateSilent(st source.State) {
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
}

func (s *stubSource) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

func (s *stubSource) subCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.subs)
}

func (s *stubSource) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *stubSource) calls() (next, prev int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nextCalls, s.prevCalls
}

func waitState(t *testing.T, ch <-chan source.State, timeout time.Duration) source.State {
	t.Helper()
	select {
	case st := <-ch:
		return st
	case <-time.After(timeout):
		t.Fatalf("timed out after %v waiting for state", timeout)
		return source.State{}
	}
}

func assertNoState(t *testing.T, ch <-chan source.State, wait time.Duration) {
	t.Helper()
	select {
	case st := <-ch:
		t.Fatalf("unexpected state notification: %+v", st)
	case <-time.After(wait):
	}
}

func TestAllInactiveReturnsEmptyStateAndNoopCommands(t *testing.T) {
	a := newStubSource(source.State{App: "PowerPoint", Page: 0})
	b := newStubSource(source.State{App: "Google スライド", Page: 0})

	m := multi.New(a, b)
	defer m.Close()

	if got := m.State(); got != (source.State{}) {
		t.Fatalf("State() = %+v, want empty State{}", got)
	}

	ctx := context.Background()
	if err := m.Next(ctx); err != nil {
		t.Fatalf("Next() = %v, want nil", err)
	}
	if err := m.Prev(ctx); err != nil {
		t.Fatalf("Prev() = %v, want nil", err)
	}

	an, ap := a.calls()
	bn, bp := b.calls()
	if an != 0 || ap != 0 || bn != 0 || bp != 0 {
		t.Fatalf("unexpected calls on inactive sources: a=(%d,%d) b=(%d,%d)", an, ap, bn, bp)
	}
}

func TestSingleActiveSourceSelectedAndCommandsForwarded(t *testing.T) {
	a := newStubSource(source.State{App: "PowerPoint"})
	b := newStubSource(source.State{App: "Google スライド"})

	m := multi.New(a, b)
	defer m.Close()

	ch, unsub := m.Subscribe()
	defer unsub()

	want := source.State{App: "PowerPoint", Title: "Slide1", Page: 1, Total: 5}
	a.SetState(want)

	if got := waitState(t, ch, time.Second); got != want {
		t.Fatalf("notified state = %+v, want %+v", got, want)
	}
	if got := m.State(); got != want {
		t.Fatalf("State() = %+v, want %+v", got, want)
	}

	ctx := context.Background()
	if err := m.Next(ctx); err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	if err := m.Prev(ctx); err != nil {
		t.Fatalf("Prev() error = %v", err)
	}

	an, ap := a.calls()
	bn, bp := b.calls()
	if an != 1 || ap != 1 || bn != 0 || bp != 0 {
		t.Fatalf("calls: a=(%d,%d) b=(%d,%d), want a=(1,1) b=(0,0)", an, ap, bn, bp)
	}

	wantErr := errors.New("boom")
	a.mu.Lock()
	a.nextErr = wantErr
	a.mu.Unlock()
	if err := m.Next(ctx); !errors.Is(err, wantErr) {
		t.Fatalf("Next() error = %v, want %v", err, wantErr)
	}
}

func TestMostRecentlyActivatedWinsAndPageChangeDoesNotReorder(t *testing.T) {
	a := newStubSource(source.State{App: "PowerPoint"})
	b := newStubSource(source.State{App: "Google スライド"})

	m := multi.New(a, b)
	defer m.Close()

	ch, unsub := m.Subscribe()
	defer unsub()

	// 1. A が発表開始 -> A が選ばれる
	a1 := source.State{App: "PowerPoint", Title: "A1", Page: 1, Total: 5}
	a.SetState(a1)
	if got := waitState(t, ch, time.Second); got != a1 {
		t.Fatalf("got %+v, want %+v", got, a1)
	}

	// 2. B が後から発表開始 -> B が選ばれる
	b1 := source.State{App: "Google スライド", Title: "B1", Page: 1, Total: 3}
	b.SetState(b1)
	if got := waitState(t, ch, time.Second); got != b1 {
		t.Fatalf("got %+v, want %+v", got, b1)
	}

	// 3. A のページ番号だけが変わっても順番は変わらず B のまま
	a2 := source.State{App: "PowerPoint", Title: "A2", Page: 2, Total: 5}
	a.SetState(a2)
	assertNoState(t, ch, 60*time.Millisecond)
	if got := m.State(); got != b1 {
		t.Fatalf("State() after A page change = %+v, want B (%+v)", got, b1)
	}

	// 命令も B へ送られる
	if err := m.Next(context.Background()); err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	an, _ := a.calls()
	bn, _ := b.calls()
	if an != 0 || bn != 1 {
		t.Fatalf("next calls: a=%d b=%d, want a=0 b=1", an, bn)
	}

	// 4. B が終了 (Page=0) -> まだ発表中の A (a2) に切り替わる
	b.SetState(source.State{App: "Google スライド", Page: 0})
	if got := waitState(t, ch, time.Second); got != a2 {
		t.Fatalf("after B inactive: got %+v, want %+v", got, a2)
	}

	// 5. A も終了 -> State{} になる
	a.SetState(source.State{App: "PowerPoint", Page: 0})
	if got := waitState(t, ch, time.Second); got != (source.State{}) {
		t.Fatalf("after all inactive: got %+v, want empty State{}", got)
	}
}

func TestStateMatchesLatestUnderlyingSource(t *testing.T) {
	initial := source.State{App: "PowerPoint", Title: "Init", Page: 1, Total: 4}
	a := newStubSource(initial)
	b := newStubSource(source.State{App: "Google スライド"})

	m := multi.New(a, b)
	defer m.Close()

	// 最初から Page>0 の source が反映されていること
	if got := m.State(); got != initial {
		t.Fatalf("initial State() = %+v, want %+v", got, initial)
	}

	// 購読通知を待たずに State() を呼んでも最新と一致すること
	updated := source.State{App: "PowerPoint", Title: "Updated", Page: 2, Total: 4}
	a.SetStateSilent(updated)
	if got := m.State(); got != updated {
		t.Fatalf("State() after silent update = %+v, want %+v", got, updated)
	}
}

func TestSubscribeNonBlockingLatestAndDoubleUnsubscribe(t *testing.T) {
	a := newStubSource(source.State{App: "PowerPoint"})
	m := multi.New(a)
	defer m.Close()

	ch, unsub := m.Subscribe()

	a.SetState(source.State{App: "PowerPoint", Page: 1, Total: 5})
	a.SetState(source.State{App: "PowerPoint", Page: 2, Total: 5})
	a.SetState(source.State{App: "PowerPoint", Page: 3, Total: 5})

	// 最終的に最新状態 (Page=3) が届くこと（途中で複数回読めてもブロックせず最後に 3 になる）
	deadline := time.After(time.Second)
	var last source.State
	for last.Page != 3 {
		select {
		case last = <-ch:
		case <-deadline:
			t.Fatalf("timed out waiting for Page=3, last=%+v", last)
		}
	}

	// 2回解除しても安全
	unsub()
	unsub()

	a.SetState(source.State{App: "PowerPoint", Page: 4, Total: 5})
	assertNoState(t, ch, 50*time.Millisecond)
}

func TestCloseStopsSubscriptionsWithoutClosingSources(t *testing.T) {
	a := newStubSource(source.State{App: "PowerPoint"})
	b := newStubSource(source.State{App: "Google スライド"})

	m := multi.New(a, b)
	if a.subCount() == 0 || b.subCount() == 0 {
		t.Fatalf("expected multi to subscribe to sources: a=%d b=%d", a.subCount(), b.subCount())
	}

	m.Close()

	if a.subCount() != 0 || b.subCount() != 0 {
		t.Errorf("subscriptions remaining after Close(): a=%d b=%d", a.subCount(), b.subCount())
	}
	if a.isClosed() || b.isClosed() {
		t.Errorf("Close() must not close underlying sources: a=%v b=%v", a.isClosed(), b.isClosed())
	}
}
