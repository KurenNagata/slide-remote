package powerpoint

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KurenNagata/slide-remote/internal/source"
)

const testTimeout = 2 * time.Second

type fakeBackend struct {
	mu sync.Mutex

	initFn     func() error
	closeFn    func()
	snapshotFn func() (source.State, error)
	nextFn     func() error
	prevFn     func() error

	initCalls     int
	closeCalls    int
	snapshotCalls int
	nextCalls     int
	prevCalls     int

	goroutineIDs map[string]struct{}
	activeCalls  int
	maxOverlap   int
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{
		goroutineIDs: make(map[string]struct{}),
	}
}

func currentGoroutineID() string {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	fields := strings.Fields(string(buf[:n]))
	if len(fields) >= 2 {
		return fields[1]
	}
	return ""
}

func (b *fakeBackend) enterCall() {
	gid := currentGoroutineID()
	b.mu.Lock()
	b.goroutineIDs[gid] = struct{}{}
	b.activeCalls++
	if b.activeCalls > b.maxOverlap {
		b.maxOverlap = b.activeCalls
	}
	b.mu.Unlock()
}

func (b *fakeBackend) leaveCall() {
	b.mu.Lock()
	b.activeCalls--
	b.mu.Unlock()
}

func (b *fakeBackend) Init() error {
	b.enterCall()
	defer b.leaveCall()

	b.mu.Lock()
	b.initCalls++
	fn := b.initFn
	b.mu.Unlock()

	if fn != nil {
		return fn()
	}
	return nil
}

func (b *fakeBackend) Close() {
	b.enterCall()
	defer b.leaveCall()

	b.mu.Lock()
	b.closeCalls++
	fn := b.closeFn
	b.mu.Unlock()

	if fn != nil {
		fn()
	}
}

func (b *fakeBackend) Snapshot() (source.State, error) {
	b.enterCall()
	defer b.leaveCall()

	b.mu.Lock()
	b.snapshotCalls++
	fn := b.snapshotFn
	b.mu.Unlock()

	if fn != nil {
		return fn()
	}
	return source.State{App: "PowerPoint"}, nil
}

func (b *fakeBackend) Next() error {
	b.enterCall()
	defer b.leaveCall()

	b.mu.Lock()
	b.nextCalls++
	fn := b.nextFn
	b.mu.Unlock()

	if fn != nil {
		return fn()
	}
	return nil
}

func (b *fakeBackend) Prev() error {
	b.enterCall()
	defer b.leaveCall()

	b.mu.Lock()
	b.prevCalls++
	fn := b.prevFn
	b.mu.Unlock()

	if fn != nil {
		return fn()
	}
	return nil
}

func (b *fakeBackend) setSnapshotFn(fn func() (source.State, error)) {
	b.mu.Lock()
	b.snapshotFn = fn
	b.mu.Unlock()
}

func (b *fakeBackend) setNextFn(fn func() error) {
	b.mu.Lock()
	b.nextFn = fn
	b.mu.Unlock()
}

func (b *fakeBackend) setPrevFn(fn func() error) {
	b.mu.Lock()
	b.prevFn = fn
	b.mu.Unlock()
}

func (b *fakeBackend) getCloseCalls() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closeCalls
}

func (b *fakeBackend) getSnapshotCalls() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.snapshotCalls
}

func (b *fakeBackend) getNextCalls() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.nextCalls
}

func (b *fakeBackend) getPrevCalls() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.prevCalls
}

func (b *fakeBackend) getGoroutineCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.goroutineIDs)
}

func (b *fakeBackend) getMaxOverlap() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.maxOverlap
}

func mustFinish(t *testing.T, d time.Duration, name string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s timed out after %v", name, d)
	}
}

func recvState(t *testing.T, ch <-chan source.State, d time.Duration) source.State {
	t.Helper()
	select {
	case st := <-ch:
		return st
	case <-time.After(d):
		t.Fatalf("timed out waiting for state notification after %v", d)
		return source.State{}
	}
}

func assertNoState(t *testing.T, ch <-chan source.State, d time.Duration) {
	t.Helper()
	select {
	case st := <-ch:
		t.Fatalf("unexpected state notification: %+v", st)
	case <-time.After(d):
	}
}

func waitUntil(t *testing.T, d time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for condition: %s", desc)
}

func TestSource_ZeroOptionsAndInitialState(t *testing.T) {
	b := newFakeBackend()
	b.setSnapshotFn(func() (source.State, error) {
		return source.State{}, ErrKeep
	})

	s := New(b, Options{})
	defer mustFinish(t, testTimeout, "Close", s.Close)

	var _ source.Source = s

	want := source.State{App: "PowerPoint"}
	if got := s.State(); got != want {
		t.Fatalf("initial State() = %+v, want %+v", got, want)
	}
}

func TestWorker_SingleGoroutine(t *testing.T) {
	b := newFakeBackend()
	s := New(b, Options{Interval: 20 * time.Millisecond, Timeout: time.Second})

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	if err := s.Next(ctx); err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	if err := s.Prev(ctx); err != nil {
		t.Fatalf("Prev() error = %v", err)
	}
	mustFinish(t, testTimeout, "Close", s.Close)

	if got := b.getGoroutineCount(); got != 1 {
		t.Errorf("backend methods were called from %d goroutines, want 1", got)
	}
	if got := b.getMaxOverlap(); got != 1 {
		t.Errorf("backend max concurrent calls = %d, want 1", got)
	}
}

func TestWorker_PollingUpdateAndInitialState(t *testing.T) {
	b := newFakeBackend()
	b.setSnapshotFn(func() (source.State, error) {
		return source.State{}, ErrKeep
	})

	s := New(b, Options{Interval: 15 * time.Millisecond, Timeout: time.Second})
	defer mustFinish(t, testTimeout, "Close", s.Close)

	if got, want := s.State(), (source.State{App: "PowerPoint"}); got != want {
		t.Fatalf("initial State() = %+v, want %+v", got, want)
	}

	ch, unsub := s.Subscribe()
	defer unsub()

	want := source.State{
		App:   "PowerPoint",
		Title: "Intro",
		Note:  "Speaker note",
		Page:  1,
		Total: 5,
	}
	b.setSnapshotFn(func() (source.State, error) {
		return want, nil
	})

	got := recvState(t, ch, testTimeout)
	if got != want {
		t.Fatalf("notified state = %+v, want %+v", got, want)
	}
	if gotState := s.State(); gotState != want {
		t.Fatalf("State() = %+v, want %+v", gotState, want)
	}
}

func TestWorker_SnapshotErrors(t *testing.T) {
	b := newFakeBackend()
	slide2 := source.State{
		App:   "PowerPoint",
		Title: "Slide 2",
		Note:  "Note 2",
		Page:  2,
		Total: 5,
	}
	b.setSnapshotFn(func() (source.State, error) {
		return slide2, nil
	})

	s := New(b, Options{Interval: 15 * time.Millisecond, IdleInterval: 15 * time.Millisecond, Timeout: time.Second})
	defer mustFinish(t, testTimeout, "Close", s.Close)

	ch, unsub := s.Subscribe()
	defer unsub()

	waitUntil(t, testTimeout, "state becomes slide2", func() bool {
		return s.State() == slide2
	})
	// 初期通知があれば読み捨てる
	select {
	case <-ch:
	default:
	}

	// ErrKeep では直前の状態を保ち、通知しない
	b.setSnapshotFn(func() (source.State, error) {
		return source.State{}, ErrKeep
	})
	before := b.getSnapshotCalls()
	waitUntil(t, testTimeout, "ErrKeep snapshots", func() bool {
		return b.getSnapshotCalls() >= before+2
	})
	if got := s.State(); got != slide2 {
		t.Fatalf("State() after ErrKeep = %+v, want %+v", got, slide2)
	}
	assertNoState(t, ch, 50*time.Millisecond)

	// wrap された ErrKeep でも直前の状態を保ち、通知しない
	b.setSnapshotFn(func() (source.State, error) {
		return source.State{}, fmt.Errorf("dialog open: %w", ErrKeep)
	})
	before = b.getSnapshotCalls()
	waitUntil(t, testTimeout, "wrapped ErrKeep snapshots", func() bool {
		return b.getSnapshotCalls() >= before+2
	})
	if got := s.State(); got != slide2 {
		t.Fatalf("State() after wrapped ErrKeep = %+v, want %+v", got, slide2)
	}
	assertNoState(t, ch, 50*time.Millisecond)

	// ErrKeep 以外のエラーでは初期状態に戻る
	b.setSnapshotFn(func() (source.State, error) {
		return source.State{}, errors.New("powerpoint not running")
	})
	emptyState := source.State{App: "PowerPoint"}
	if got := recvState(t, ch, testTimeout); got != emptyState {
		t.Fatalf("notified state after error = %+v, want %+v", got, emptyState)
	}
	if got := s.State(); got != emptyState {
		t.Fatalf("State() after error = %+v, want %+v", got, emptyState)
	}

	// エラーが続いても重複通知しない
	before = b.getSnapshotCalls()
	waitUntil(t, testTimeout, "repeated error snapshots", func() bool {
		return b.getSnapshotCalls() >= before+2
	})
	assertNoState(t, ch, 50*time.Millisecond)

	// 正常な Snapshot が返れば復帰する
	slide1 := source.State{
		App:   "PowerPoint",
		Title: "Slide 1",
		Page:  1,
		Total: 3,
	}
	b.setSnapshotFn(func() (source.State, error) {
		return slide1, nil
	})
	if got := recvState(t, ch, testTimeout); got != slide1 {
		t.Fatalf("notified state after recovery = %+v, want %+v", got, slide1)
	}
	if got := s.State(); got != slide1 {
		t.Fatalf("State() after recovery = %+v, want %+v", got, slide1)
	}
}

func TestWorker_SubscribeNotification(t *testing.T) {
	b := newFakeBackend()
	var mu sync.Mutex
	cur := source.State{App: "PowerPoint", Title: "Slide 1", Page: 1, Total: 4}

	b.setSnapshotFn(func() (source.State, error) {
		mu.Lock()
		defer mu.Unlock()
		return cur, nil
	})
	b.setNextFn(func() error {
		mu.Lock()
		defer mu.Unlock()
		cur.Page++
		cur.Title = fmt.Sprintf("Slide %d", cur.Page)
		return nil
	})

	s := New(b, Options{Interval: time.Hour, Timeout: time.Second})
	defer mustFinish(t, testTimeout, "Close", s.Close)

	ch1, unsub1 := s.Subscribe()
	ch2, unsub2 := s.Subscribe()
	defer unsub2()

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	// 遅い購読者(ch1, ch2)が読まなくても Next はブロックせず、最新1件だけが保持される
	for range 3 {
		if err := s.Next(ctx); err != nil {
			t.Fatalf("Next() error = %v", err)
		}
	}

	wantLatest := source.State{App: "PowerPoint", Title: "Slide 4", Page: 4, Total: 4}
	if got := recvState(t, ch1, testTimeout); got != wantLatest {
		t.Fatalf("ch1 latest state = %+v, want %+v", got, wantLatest)
	}
	if got := recvState(t, ch2, testTimeout); got != wantLatest {
		t.Fatalf("ch2 latest state = %+v, want %+v", got, wantLatest)
	}
	// 最新1件だけなので追加の古い通知は残っていない
	assertNoState(t, ch1, 50*time.Millisecond)
	assertNoState(t, ch2, 50*time.Millisecond)

	// 同じ状態のまま Snapshot が走っても通知されない
	b.setNextFn(func() error { return nil })
	if err := s.Next(ctx); err != nil {
		t.Fatalf("Next() with no state change error = %v", err)
	}
	assertNoState(t, ch1, 50*time.Millisecond)
	assertNoState(t, ch2, 50*time.Millisecond)

	// unsub1 は2回呼んでも安全で、解除後は通知されない
	unsub1()
	unsub1()

	b.setNextFn(func() error {
		mu.Lock()
		defer mu.Unlock()
		cur = source.State{App: "PowerPoint", Title: "Slide 5", Page: 5, Total: 5}
		return nil
	})
	if err := s.Next(ctx); err != nil {
		t.Fatalf("Next() after unsub1 error = %v", err)
	}

	wantSlide5 := source.State{App: "PowerPoint", Title: "Slide 5", Page: 5, Total: 5}
	if got := recvState(t, ch2, testTimeout); got != wantSlide5 {
		t.Fatalf("ch2 state after unsub1 = %+v, want %+v", got, wantSlide5)
	}
	assertNoState(t, ch1, 50*time.Millisecond)
}

func TestWorker_StateNonBlockingWhenBackendStuck(t *testing.T) {
	b := newFakeBackend()
	entered := make(chan struct{})
	release := make(chan struct{})
	var enterOnce sync.Once
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()

	b.setSnapshotFn(func() (source.State, error) {
		enterOnce.Do(func() { close(entered) })
		<-release
		return source.State{App: "PowerPoint", Page: 1, Total: 1}, nil
	})

	s := New(b, Options{Interval: 10 * time.Millisecond, Timeout: time.Second})
	defer func() {
		unblock()
		mustFinish(t, testTimeout, "Close", s.Close)
	}()

	select {
	case <-entered:
	case <-time.After(testTimeout):
		t.Fatal("timed out waiting for Snapshot to enter")
	}

	var got source.State
	mustFinish(t, 200*time.Millisecond, "State() while backend stuck", func() {
		got = s.State()
	})
	want := source.State{App: "PowerPoint"}
	if got != want {
		t.Fatalf("State() while stuck = %+v, want %+v", got, want)
	}
}

func TestWorker_NextAndPrevImmediateSnapshot(t *testing.T) {
	b := newFakeBackend()
	var mu sync.Mutex
	page := 1
	b.setSnapshotFn(func() (source.State, error) {
		mu.Lock()
		defer mu.Unlock()
		return source.State{
			App:   "PowerPoint",
			Title: fmt.Sprintf("Page %d", page),
			Page:  page,
			Total: 5,
		}, nil
	})
	b.setNextFn(func() error {
		mu.Lock()
		page++
		mu.Unlock()
		return nil
	})
	b.setPrevFn(func() error {
		mu.Lock()
		page--
		mu.Unlock()
		return nil
	})

	// 長い Interval を使い、ポーリングではなく Next/Prev 直後の Snapshot で反映されることを検証
	s := New(b, Options{Interval: time.Hour, Timeout: time.Second})
	defer mustFinish(t, testTimeout, "Close", s.Close)

	ch, unsub := s.Subscribe()
	defer unsub()

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	if err := s.Next(ctx); err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	wantPage2 := source.State{App: "PowerPoint", Title: "Page 2", Page: 2, Total: 5}
	if got := s.State(); got != wantPage2 {
		t.Fatalf("State() after Next = %+v, want %+v", got, wantPage2)
	}
	if got := recvState(t, ch, testTimeout); got != wantPage2 {
		t.Fatalf("notified state after Next = %+v, want %+v", got, wantPage2)
	}

	if err := s.Prev(ctx); err != nil {
		t.Fatalf("Prev() error = %v", err)
	}
	wantPage1 := source.State{App: "PowerPoint", Title: "Page 1", Page: 1, Total: 5}
	if got := s.State(); got != wantPage1 {
		t.Fatalf("State() after Prev = %+v, want %+v", got, wantPage1)
	}
	if got := recvState(t, ch, testTimeout); got != wantPage1 {
		t.Fatalf("notified state after Prev = %+v, want %+v", got, wantPage1)
	}

	// backend のエラーを返す
	wantErr := errors.New("com error")
	b.setNextFn(func() error { return wantErr })
	if err := s.Next(ctx); err == nil {
		t.Fatal("Next() error = nil, want non-nil")
	}
	b.setPrevFn(func() error { return wantErr })
	if err := s.Prev(ctx); err == nil {
		t.Fatal("Prev() error = nil, want non-nil")
	}
}

func TestWorker_CommandCanceledOrTimedOutNotExecuted(t *testing.T) {
	t.Run("ctx_cancel", func(t *testing.T) {
		b := newFakeBackend()
		entered := make(chan struct{})
		release := make(chan struct{})
		var enterOnce sync.Once
		var releaseOnce sync.Once
		unblock := func() { releaseOnce.Do(func() { close(release) }) }
		defer unblock()

		b.setSnapshotFn(func() (source.State, error) {
			enterOnce.Do(func() {
				close(entered)
				<-release
			})
			return source.State{App: "PowerPoint", Page: 1, Total: 1}, nil
		})

		s := New(b, Options{Interval: 10 * time.Millisecond, Timeout: 2 * time.Second})
		defer func() {
			unblock()
			mustFinish(t, testTimeout, "Close", s.Close)
		}()

		select {
		case <-entered:
		case <-time.After(testTimeout):
			t.Fatal("timed out waiting for Snapshot to block")
		}

		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
		defer cancel()
		if err := s.Prev(ctx); err == nil {
			t.Fatal("Prev(canceled ctx) error = nil, want non-nil")
		}

		// backend を復帰させ、別の命令を通してワーカーのキューを完全に処理させる
		unblock()
		flushCtx, flushCancel := context.WithTimeout(context.Background(), testTimeout)
		defer flushCancel()
		if err := s.Next(flushCtx); err != nil {
			t.Fatalf("Next() after unblock error = %v", err)
		}

		if got := b.getPrevCalls(); got != 0 {
			t.Errorf("canceled Prev was executed %d times, want 0", got)
		}
		if got := b.getNextCalls(); got != 1 {
			t.Errorf("Next calls = %d, want 1", got)
		}
	})

	t.Run("options_timeout", func(t *testing.T) {
		b := newFakeBackend()
		entered := make(chan struct{})
		release := make(chan struct{})
		var enterOnce sync.Once
		var releaseOnce sync.Once
		unblock := func() { releaseOnce.Do(func() { close(release) }) }
		defer unblock()

		b.setSnapshotFn(func() (source.State, error) {
			enterOnce.Do(func() {
				close(entered)
				<-release
			})
			return source.State{App: "PowerPoint", Page: 1, Total: 1}, nil
		})

		s := New(b, Options{Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond})
		defer func() {
			unblock()
			mustFinish(t, testTimeout, "Close", s.Close)
		}()

		select {
		case <-entered:
		case <-time.After(testTimeout):
			t.Fatal("timed out waiting for Snapshot to block")
		}

		var prevErr error
		mustFinish(t, testTimeout, "Prev with Options.Timeout", func() {
			prevErr = s.Prev(context.Background())
		})
		if prevErr == nil {
			t.Fatal("Prev() error = nil, want timeout error")
		}

		unblock()
		flushCtx, flushCancel := context.WithTimeout(context.Background(), testTimeout)
		defer flushCancel()
		if err := s.Next(flushCtx); err != nil {
			t.Fatalf("Next() after unblock error = %v", err)
		}

		if got := b.getPrevCalls(); got != 0 {
			t.Errorf("timed out Prev was executed %d times, want 0", got)
		}
	})
}

func TestWorker_Close(t *testing.T) {
	b := newFakeBackend()
	s := New(b, Options{Interval: 20 * time.Millisecond, Timeout: time.Second})

	mustFinish(t, testTimeout, "first Close", s.Close)
	mustFinish(t, testTimeout, "second Close", s.Close)

	if got := b.getCloseCalls(); got != 1 {
		t.Errorf("backend.Close() called %d times, want 1", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	var nextErr, prevErr error
	mustFinish(t, testTimeout, "Next after Close", func() {
		nextErr = s.Next(ctx)
	})
	if nextErr == nil {
		t.Error("Next() after Close error = nil, want non-nil")
	}

	mustFinish(t, testTimeout, "Prev after Close", func() {
		prevErr = s.Prev(ctx)
	})
	if prevErr == nil {
		t.Error("Prev() after Close error = nil, want non-nil")
	}
}

func TestWorker_InitError(t *testing.T) {
	b := newFakeBackend()
	b.initFn = func() error {
		return errors.New("com init failed")
	}

	var s *Source
	mustFinish(t, testTimeout, "New with Init error", func() {
		s = New(b, Options{Interval: 20 * time.Millisecond, Timeout: 200 * time.Millisecond})
	})
	if s == nil {
		t.Fatal("New() returned nil on Init error")
	}
	defer mustFinish(t, testTimeout, "Close after Init error", s.Close)

	if got, want := s.State(), (source.State{App: "PowerPoint"}); got != want {
		t.Fatalf("State() on Init error = %+v, want %+v", got, want)
	}

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	var nextErr, prevErr error
	mustFinish(t, testTimeout, "Next on Init error", func() {
		nextErr = s.Next(ctx)
	})
	if nextErr == nil {
		t.Error("Next() on Init error = nil, want non-nil")
	}

	mustFinish(t, testTimeout, "Prev on Init error", func() {
		prevErr = s.Prev(ctx)
	})
	if prevErr == nil {
		t.Error("Prev() on Init error = nil, want non-nil")
	}
}

func TestWorker_CloseDoesNotHangWhenBackendStuck(t *testing.T) {
	b := newFakeBackend()
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	var once sync.Once
	b.setSnapshotFn(func() (source.State, error) {
		once.Do(func() { close(entered) })
		<-release
		return source.State{App: "PowerPoint"}, nil
	})

	s := New(b, Options{Interval: 10 * time.Millisecond, Timeout: 100 * time.Millisecond})
	<-entered
	mustFinish(t, testTimeout, "Close while backend stuck", s.Close)
}

func TestWorker_IdleIntervalWhenNotPresenting(t *testing.T) {
	b := newFakeBackend()
	b.setSnapshotFn(func() (source.State, error) {
		return source.State{App: "PowerPoint"}, nil
	})

	s := New(b, Options{
		Interval:     20 * time.Millisecond,
		IdleInterval: 350 * time.Millisecond,
		Timeout:      time.Second,
	})
	defer mustFinish(t, testTimeout, "Close", s.Close)

	waitUntil(t, testTimeout, "initial snapshot", func() bool {
		return b.getSnapshotCalls() >= 1
	})

	before := b.getSnapshotCalls()
	time.Sleep(150 * time.Millisecond)
	if got := b.getSnapshotCalls() - before; got > 0 {
		t.Fatalf("snapshot calls during idle window = %d, want 0 (Interval would fire ~7 times)", got)
	}

	waitUntil(t, testTimeout, "next snapshot after IdleInterval", func() bool {
		return b.getSnapshotCalls() >= before+1
	})
}

func TestWorker_DefaultIdleInterval(t *testing.T) {
	b := newFakeBackend()
	b.setSnapshotFn(func() (source.State, error) {
		return source.State{App: "PowerPoint"}, nil
	})

	// IdleInterval 未指定(0)のときは既定値 1 秒が使われる
	s := New(b, Options{
		Interval: 20 * time.Millisecond,
		Timeout:  time.Second,
	})
	defer mustFinish(t, testTimeout, "Close", s.Close)

	waitUntil(t, testTimeout, "initial snapshot", func() bool {
		return b.getSnapshotCalls() >= 1
	})

	before := b.getSnapshotCalls()
	time.Sleep(300 * time.Millisecond)
	if got := b.getSnapshotCalls() - before; got > 0 {
		t.Fatalf("snapshot calls during default idle window = %d, want 0", got)
	}

	waitUntil(t, testTimeout, "next snapshot after default 1s IdleInterval", func() bool {
		return b.getSnapshotCalls() >= before+1
	})
}

func TestWorker_IntervalSwitchesByPresentingState(t *testing.T) {
	b := newFakeBackend()
	var mu sync.Mutex
	cur := source.State{App: "PowerPoint", Title: "Slide 1", Page: 1, Total: 5}
	b.setSnapshotFn(func() (source.State, error) {
		mu.Lock()
		defer mu.Unlock()
		return cur, nil
	})

	s := New(b, Options{
		Interval:     20 * time.Millisecond,
		IdleInterval: 400 * time.Millisecond,
		Timeout:      time.Second,
	})
	defer mustFinish(t, testTimeout, "Close", s.Close)

	waitUntil(t, testTimeout, "presenting state", func() bool {
		return s.State().Page == 1
	})

	// 発表中(Page>0)は Interval(20ms) で速くポーリングされる
	beforeFast := b.getSnapshotCalls()
	waitUntil(t, 300*time.Millisecond, "fast snapshots while presenting", func() bool {
		return b.getSnapshotCalls() >= beforeFast+3
	})

	// 発表終了(Page==0)になると IdleInterval(400ms) に切り替わる
	mu.Lock()
	cur = source.State{App: "PowerPoint"}
	mu.Unlock()

	waitUntil(t, testTimeout, "idle state", func() bool {
		return s.State().Page == 0
	})

	beforeIdle := b.getSnapshotCalls()
	time.Sleep(200 * time.Millisecond)
	if got := b.getSnapshotCalls() - beforeIdle; got > 1 {
		t.Fatalf("snapshot calls after returning to idle = %d, want <= 1", got)
	}
}

func TestWorker_ErrKeepPreservesPollingSpeed(t *testing.T) {
	t.Run("presenting_stays_fast", func(t *testing.T) {
		b := newFakeBackend()
		b.setSnapshotFn(func() (source.State, error) {
			return source.State{App: "PowerPoint", Title: "Slide 1", Page: 1, Total: 3}, nil
		})

		s := New(b, Options{
			Interval:     20 * time.Millisecond,
			IdleInterval: 400 * time.Millisecond,
			Timeout:      time.Second,
		})
		defer mustFinish(t, testTimeout, "Close", s.Close)

		waitUntil(t, testTimeout, "presenting state", func() bool {
			return s.State().Page == 1
		})

		b.setSnapshotFn(func() (source.State, error) {
			return source.State{}, ErrKeep
		})

		before := b.getSnapshotCalls()
		waitUntil(t, 300*time.Millisecond, "fast snapshots continue on ErrKeep", func() bool {
			return b.getSnapshotCalls() >= before+3
		})
	})

	t.Run("idle_stays_slow", func(t *testing.T) {
		b := newFakeBackend()
		b.setSnapshotFn(func() (source.State, error) {
			return source.State{}, ErrKeep
		})

		s := New(b, Options{
			Interval:     20 * time.Millisecond,
			IdleInterval: 400 * time.Millisecond,
			Timeout:      time.Second,
		})
		defer mustFinish(t, testTimeout, "Close", s.Close)

		waitUntil(t, testTimeout, "initial ErrKeep snapshot", func() bool {
			return b.getSnapshotCalls() >= 1
		})

		before := b.getSnapshotCalls()
		time.Sleep(200 * time.Millisecond)
		if got := b.getSnapshotCalls() - before; got > 1 {
			t.Fatalf("snapshot calls during idle ErrKeep = %d, want <= 1", got)
		}
	})
}

func TestWorker_NextPrevImmediateSnapshotWhileIdle(t *testing.T) {
	b := newFakeBackend()
	var mu sync.Mutex
	cur := source.State{App: "PowerPoint"}
	b.setSnapshotFn(func() (source.State, error) {
		mu.Lock()
		defer mu.Unlock()
		return cur, nil
	})
	b.setNextFn(func() error {
		mu.Lock()
		cur = source.State{App: "PowerPoint", Title: "Slide 1", Page: 1, Total: 5}
		mu.Unlock()
		return nil
	})

	s := New(b, Options{
		Interval:     20 * time.Millisecond,
		IdleInterval: time.Hour,
		Timeout:      time.Second,
	})
	defer mustFinish(t, testTimeout, "Close", s.Close)

	waitUntil(t, testTimeout, "initial snapshot", func() bool {
		return b.getSnapshotCalls() >= 1
	})

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	if err := s.Next(ctx); err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	want := source.State{App: "PowerPoint", Title: "Slide 1", Page: 1, Total: 5}
	if got := s.State(); got != want {
		t.Fatalf("State() after Next while idle = %+v, want %+v", got, want)
	}

	// Next 直後の Snapshot で Page>0 になったので、以後は Interval(20ms) でポーリングされる
	before := b.getSnapshotCalls()
	waitUntil(t, 300*time.Millisecond, "fast snapshots after Next starts presenting", func() bool {
		return b.getSnapshotCalls() >= before+3
	})
}
