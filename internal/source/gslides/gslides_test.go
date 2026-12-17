package gslides_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/KurenNagata/slide-remote/internal/source"
	"github.com/KurenNagata/slide-remote/internal/source/gslides"
)

const appName = "Google スライド"

func recvState(t *testing.T, ch <-chan source.State, timeout time.Duration) source.State {
	t.Helper()
	select {
	case st := <-ch:
		return st
	case <-time.After(timeout):
		t.Fatalf("timed out after %v waiting for state update", timeout)
		return source.State{}
	}
}

func assertNoState(t *testing.T, ch <-chan source.State, wait time.Duration) {
	t.Helper()
	select {
	case st := <-ch:
		t.Fatalf("unexpected state update: %+v", st)
	case <-time.After(wait):
	}
}

func TestInitialStateAndNoConnectionCommands(t *testing.T) {
	s := gslides.New(gslides.Options{})
	defer s.Close()

	if st := s.State(); st.Page != 0 {
		t.Fatalf("initial State().Page = %d, want 0 (state=%+v)", st.Page, st)
	}

	ctx := context.Background()
	if err := s.Next(ctx); err == nil {
		t.Error("Next() without connection = nil, want error")
	}
	if err := s.Prev(ctx); err == nil {
		t.Error("Prev() without connection = nil, want error")
	}
}

func TestAttachUpdateAppOverrideAndDedup(t *testing.T) {
	s := gslides.New(gslides.Options{})
	defer s.Close()

	ch, unsub := s.Subscribe()
	defer unsub()

	update, _, _ := s.Attach(func(string) error { return nil })

	update(source.State{
		App:   "IgnoredApp",
		Title: "タイトル1",
		Note:  "ノート1",
		Page:  2,
		Total: 10,
	})

	want := source.State{
		App:   appName,
		Title: "タイトル1",
		Note:  "ノート1",
		Page:  2,
		Total: 10,
	}
	if got := s.State(); got != want {
		t.Fatalf("State() = %+v, want %+v", got, want)
	}
	if got := recvState(t, ch, time.Second); got != want {
		t.Fatalf("subscribed state = %+v, want %+v", got, want)
	}

	// 同じ状態を再送しても変化がないため通知されない
	update(source.State{
		App:   "AnotherApp",
		Title: "タイトル1",
		Note:  "ノート1",
		Page:  2,
		Total: 10,
	})
	assertNoState(t, ch, 50*time.Millisecond)
}

func TestNextPrevAndCanceledContext(t *testing.T) {
	s := gslides.New(gslides.Options{})
	defer s.Close()

	var cmds []string
	var sendErr error
	s.Attach(func(cmd string) error {
		cmds = append(cmds, cmd)
		return sendErr
	})

	ctx := context.Background()
	if err := s.Next(ctx); err != nil {
		t.Fatalf("Next() error = %v, want nil", err)
	}
	if err := s.Prev(ctx); err != nil {
		t.Fatalf("Prev() error = %v, want nil", err)
	}
	if len(cmds) != 2 || cmds[0] != "next" || cmds[1] != "prev" {
		t.Fatalf("sent cmds = %v, want [next prev]", cmds)
	}

	wantErr := errors.New("send failed")
	sendErr = wantErr
	if err := s.Next(ctx); !errors.Is(err, wantErr) {
		t.Fatalf("Next() error = %v, want %v", err, wantErr)
	}
	if err := s.Prev(ctx); !errors.Is(err, wantErr) {
		t.Fatalf("Prev() error = %v, want %v", err, wantErr)
	}

	// 取り消し済みコンテキストでは send を呼ばずにエラーを返す
	sendErr = nil
	cmds = nil
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := s.Next(canceledCtx); err == nil {
		t.Error("Next(canceledCtx) = nil, want error")
	}
	if err := s.Prev(canceledCtx); err == nil {
		t.Error("Prev(canceledCtx) = nil, want error")
	}
	if len(cmds) != 0 {
		t.Fatalf("send called with canceled ctx: cmds = %v", cmds)
	}
}

func TestGoneResetsImmediately(t *testing.T) {
	s := gslides.New(gslides.Options{Grace: 5 * time.Second})
	defer s.Close()

	ch, unsub := s.Subscribe()
	defer unsub()

	update, gone, _ := s.Attach(func(string) error { return nil })
	update(source.State{Title: "T", Page: 1, Total: 3})
	_ = recvState(t, ch, time.Second)

	gone()

	want := source.State{App: appName}
	if got := s.State(); got != want {
		t.Fatalf("State() after gone = %+v, want %+v", got, want)
	}
	if got := recvState(t, ch, 200*time.Millisecond); got != want {
		t.Fatalf("subscribed state after gone = %+v, want %+v", got, want)
	}
}

func TestDetachGracePeriod(t *testing.T) {
	const grace = 80 * time.Millisecond
	s := gslides.New(gslides.Options{Grace: grace})
	defer s.Close()

	ch, unsub := s.Subscribe()
	defer unsub()

	update, _, detach := s.Attach(func(string) error { return nil })
	active := source.State{App: appName, Title: "Slide", Note: "Note", Page: 3, Total: 5}
	update(active)
	_ = recvState(t, ch, time.Second)

	detach()

	// 切断後は接続がないため命令はエラーになる
	if err := s.Next(context.Background()); err == nil {
		t.Error("Next() after detach = nil, want error")
	}

	// Grace 期間内は直前の状態を維持する
	time.Sleep(20 * time.Millisecond)
	if got := s.State(); got != active {
		t.Fatalf("State() during grace = %+v, want %+v", got, active)
	}

	// Grace 経過後にリセットされる
	want := source.State{App: appName}
	if got := recvState(t, ch, time.Second); got != want {
		t.Fatalf("subscribed state after grace = %+v, want %+v", got, want)
	}
	if got := s.State(); got != want {
		t.Fatalf("State() after grace = %+v, want %+v", got, want)
	}
}

func TestDetachGraceCanceledByReattachAndUpdate(t *testing.T) {
	const grace = 80 * time.Millisecond
	s := gslides.New(gslides.Options{Grace: grace})
	defer s.Close()

	update1, _, detach1 := s.Attach(func(string) error { return nil })
	update1(source.State{Title: "S1", Page: 1, Total: 3})
	detach1()

	update2, _, _ := s.Attach(func(string) error { return nil })
	want := source.State{App: appName, Title: "S2", Page: 2, Total: 3}
	update2(want)

	// Grace より長く待っても状態が消えないこと
	time.Sleep(grace * 2)
	if got := s.State(); got != want {
		t.Fatalf("State() after grace elapsed with reattach = %+v, want %+v", got, want)
	}
}

func TestAttachDuringGraceResetsGraceTimer(t *testing.T) {
	const grace = 300 * time.Millisecond
	s := gslides.New(gslides.Options{Grace: grace})
	defer s.Close()

	ch, unsub := s.Subscribe()
	defer unsub()

	update1, _, detach1 := s.Attach(func(string) error { return nil })
	active := source.State{App: appName, Title: "S1", Note: "N1", Page: 1, Total: 3}
	update1(active)
	_ = recvState(t, ch, time.Second)

	detach1()

	// 元の Grace 期限(300ms)の半分経過した時点で update 無しの Attach を行う
	time.Sleep(150 * time.Millisecond)
	s.Attach(func(string) error { return nil })

	// 元の期限(300ms)を過ぎても、数え直した期限(約450ms)前なので状態は消えない
	assertNoState(t, ch, 220*time.Millisecond)
	if got := s.State(); got != active {
		t.Fatalf("State() past original grace after reattach = %+v, want %+v", got, active)
	}

	// 数え直した期限を過ぎるとリセットされる
	want := source.State{App: appName}
	if got := recvState(t, ch, 500*time.Millisecond); got != want {
		t.Fatalf("subscribed state after reset grace = %+v, want %+v", got, want)
	}
	if got := s.State(); got != want {
		t.Fatalf("State() after reset grace = %+v, want %+v", got, want)
	}
}

func TestNewAttachReplacesPrevious(t *testing.T) {
	s := gslides.New(gslides.Options{Grace: 50 * time.Millisecond})
	defer s.Close()

	var cmds1, cmds2 []string
	update1, gone1, detach1 := s.Attach(func(cmd string) error {
		cmds1 = append(cmds1, cmd)
		return nil
	})
	update1(source.State{Title: "Old", Page: 1, Total: 4})

	update2, _, _ := s.Attach(func(cmd string) error {
		cmds2 = append(cmds2, cmd)
		return nil
	})

	// 前の接続からの操作はすべて無視される
	update1(source.State{Title: "Stale", Page: 9, Total: 9})
	gone1()
	detach1()

	wantBefore := source.State{App: appName, Title: "Old", Page: 1, Total: 4}
	if got := s.State(); got != wantBefore {
		t.Fatalf("State() after stale callbacks = %+v, want %+v", got, wantBefore)
	}

	// 新しい接続の update と命令が有効
	wantAfter := source.State{App: appName, Title: "New", Page: 2, Total: 4}
	update2(wantAfter)
	if got := s.State(); got != wantAfter {
		t.Fatalf("State() after update2 = %+v, want %+v", got, wantAfter)
	}

	if err := s.Next(context.Background()); err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	if len(cmds1) != 0 {
		t.Errorf("old connection received cmds: %v", cmds1)
	}
	if len(cmds2) != 1 || cmds2[0] != "next" {
		t.Errorf("new connection cmds = %v, want [next]", cmds2)
	}

	// 古い detach1 の Grace が発火していないこと
	time.Sleep(100 * time.Millisecond)
	if got := s.State(); got != wantAfter {
		t.Fatalf("State() after stale detach grace = %+v, want %+v", got, wantAfter)
	}
}

func TestSubscribeNonBlockingLatestAndDoubleUnsubscribe(t *testing.T) {
	s := gslides.New(gslides.Options{})
	defer s.Close()

	ch, unsub := s.Subscribe()
	update, _, _ := s.Attach(func(string) error { return nil })

	// 読み取らずに複数回更新してもブロックせず最新1件だけ残る
	update(source.State{Page: 1, Total: 5})
	update(source.State{Page: 2, Total: 5})
	update(source.State{Page: 3, Total: 5})

	got := recvState(t, ch, time.Second)
	if got.Page != 3 {
		t.Fatalf("received Page = %d, want latest 3", got.Page)
	}
	assertNoState(t, ch, 30*time.Millisecond)

	// 解除は2回呼んでも安全
	unsub()
	unsub()

	update(source.State{Page: 4, Total: 5})
	assertNoState(t, ch, 30*time.Millisecond)
}
