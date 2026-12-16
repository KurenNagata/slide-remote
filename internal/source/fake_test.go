package source_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/KurenNagata/slide-remote/internal/source"
)

func TestStateJSONTags(t *testing.T) {
	st := source.State{
		App:   "テスト",
		Title: "タイトル1",
		Note:  "ノート1",
		Page:  1,
		Total: 4,
	}

	b, err := json.Marshal(st)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	wantKeys := []string{"app", "title", "note", "page", "total"}
	if len(got) != len(wantKeys) {
		t.Fatalf("got %d keys (%v), want %d keys (%v)", len(got), got, len(wantKeys), wantKeys)
	}
	for _, k := range wantKeys {
		if _, ok := got[k]; !ok {
			t.Errorf("missing JSON key %q in %s", k, string(b))
		}
	}
}

func TestFakeInitialAndNavigation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	f := source.NewFake()
	st := f.State()

	if st.App != "テスト" {
		t.Errorf("App = %q, want %q", st.App, "テスト")
	}
	if st.Page != 1 {
		t.Errorf("initial Page = %d, want 1", st.Page)
	}
	if st.Total != 4 {
		t.Errorf("Total = %d, want 4", st.Total)
	}

	// 最初のページで Prev しても変わらずエラーなし
	if err := f.Prev(ctx); err != nil {
		t.Fatalf("Prev at first page returned error: %v", err)
	}
	if got := f.State(); got != st {
		t.Errorf("state changed after Prev at first page: got %+v, want %+v", got, st)
	}

	// 2, 3, 4 ページへ進む
	for wantPage := 2; wantPage <= 4; wantPage++ {
		if err := f.Next(ctx); err != nil {
			t.Fatalf("Next to page %d returned error: %v", wantPage, err)
		}
		got := f.State()
		if got.Page != wantPage {
			t.Errorf("Page = %d, want %d", got.Page, wantPage)
		}
		if got.Total != 4 {
			t.Errorf("Total = %d, want 4", got.Total)
		}
		if got.App != "テスト" {
			t.Errorf("App = %q, want %q", got.App, "テスト")
		}
	}

	// 最後のページで Next しても変わらずエラーなし
	last := f.State()
	if err := f.Next(ctx); err != nil {
		t.Fatalf("Next at last page returned error: %v", err)
	}
	if got := f.State(); got != last {
		t.Errorf("state changed after Next at last page: got %+v, want %+v", got, last)
	}

	// 3, 2, 1 ページへ戻る
	for wantPage := 3; wantPage >= 1; wantPage-- {
		if err := f.Prev(ctx); err != nil {
			t.Fatalf("Prev to page %d returned error: %v", wantPage, err)
		}
		if got := f.State().Page; got != wantPage {
			t.Errorf("Page = %d, want %d", got, wantPage)
		}
	}
}

func TestFakeSubscribeNotifiesOnChangeOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	f := source.NewFake()
	ch1, unsub1 := f.Subscribe()
	defer unsub1()
	ch2, unsub2 := f.Subscribe()
	defer unsub2()

	// 境界での Prev（変化なし）は通知しない
	if err := f.Prev(ctx); err != nil {
		t.Fatalf("Prev failed: %v", err)
	}
	select {
	case st := <-ch1:
		t.Fatalf("unexpected notification on no-op Prev: %+v", st)
	case <-time.After(50 * time.Millisecond):
	}

	// Next（変化あり）は全購読者に通知する
	if err := f.Next(ctx); err != nil {
		t.Fatalf("Next failed: %v", err)
	}

	for i, ch := range []<-chan source.State{ch1, ch2} {
		select {
		case st := <-ch:
			if st.Page != 2 {
				t.Errorf("subscriber %d got Page = %d, want 2", i+1, st.Page)
			}
		case <-ctx.Done():
			t.Fatalf("subscriber %d did not receive notification", i+1)
		}
	}
}

func TestFakeSubscribeNonBlockingKeepsLatest(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	f := source.NewFake()
	ch, unsub := f.Subscribe()
	defer unsub()

	// 購読側が読まずに複数回進めてもブロックしない
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 3 {
			if err := f.Next(ctx); err != nil {
				t.Errorf("Next failed: %v", err)
				return
			}
		}
	}()

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("Next blocked when subscriber did not read")
	}

	// 最新の状態(Page=4)だけが残っている
	select {
	case st := <-ch:
		if st.Page != 4 {
			t.Errorf("received Page = %d, want 4 (latest)", st.Page)
		}
	case <-ctx.Done():
		t.Fatal("did not receive latest state")
	}

	// 古い状態が残っていないこと
	select {
	case st := <-ch:
		t.Errorf("unexpected extra buffered state: %+v", st)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestFakeUnsubscribeIdempotent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	f := source.NewFake()
	ch, unsub := f.Subscribe()

	// 解除関数を2回呼んでもパニックしない
	unsub()
	unsub()

	// 解除後に状態が変わっても通知されない
	if err := f.Next(ctx); err != nil {
		t.Fatalf("Next failed: %v", err)
	}
	select {
	case st, ok := <-ch:
		if ok {
			t.Errorf("received notification after unsubscribe: %+v", st)
		}
	case <-time.After(50 * time.Millisecond):
	}
}
