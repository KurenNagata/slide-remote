package main

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestEnsureTailscaleServeRejectsBadPort(t *testing.T) {
	for _, port := range []string{"", "0", "-1", "65536", "--flag", "http", "08765", "8765 "} {
		called := false
		run := func(context.Context, ...string) ([]byte, error) { called = true; return nil, nil }
		if err := ensureTailscaleServe(context.Background(), port, run); err == nil {
			t.Errorf("port %q: エラーのはずが nil", port)
		}
		if called {
			t.Errorf("port %q: 不正なポートで tailscale を実行した", port)
		}
	}
}

func TestEnsureTailscaleServeReportsTimeout(t *testing.T) {
	run := func(ctx context.Context, _ ...string) ([]byte, error) {
		<-ctx.Done()
		return nil, errors.New("exit status 1")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := ensureTailscaleServe(ctx, "8765", run)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("キャンセルが errors.Is で判別できない: %v", err)
	}
}

func TestEnsureTailscaleServe(t *testing.T) {
	t.Run("serve --bg とポートで呼ぶ", func(t *testing.T) {
		var got []string
		run := func(_ context.Context, args ...string) ([]byte, error) {
			got = args
			return []byte("Available within your tailnet"), nil
		}
		if err := ensureTailscaleServe(context.Background(), "8765", run); err != nil {
			t.Fatalf("エラーなしのはずが: %v", err)
		}
		want := []string{"serve", "--bg", "8765"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("引数 = %v, want %v", got, want)
		}
	})

	t.Run("失敗したら出力を含むエラーを返す", func(t *testing.T) {
		run := func(context.Context, ...string) ([]byte, error) {
			return []byte("Serve is not enabled on your tailnet.\n"), errors.New("exit status 1")
		}
		err := ensureTailscaleServe(context.Background(), "8765", run)
		if err == nil {
			t.Fatal("エラーのはずが nil")
		}
		for _, s := range []string{"8765", "exit status 1", "Serve is not enabled"} {
			if !strings.Contains(err.Error(), s) {
				t.Errorf("エラーに %q が含まれない: %v", s, err)
			}
		}
	})

	t.Run("出力が空でも失敗を返す", func(t *testing.T) {
		run := func(context.Context, ...string) ([]byte, error) { return nil, errors.New("boom") }
		if err := ensureTailscaleServe(context.Background(), "8765", run); err == nil {
			t.Fatal("エラーのはずが nil")
		}
	})
}
