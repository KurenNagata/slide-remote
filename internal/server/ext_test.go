package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/KurenNagata/slide-remote/internal/server"
	"github.com/KurenNagata/slide-remote/internal/source"
	"github.com/KurenNagata/slide-remote/internal/source/gslides"
)

const (
	extTestToken         = "ext-secret-token-1234567890abcdef"
	extAllowedOrigin     = "chrome-extension://abcdefghijklmnop"
	extCloseCodeAuth     = websocket.StatusCode(4001)
	extCloseCodeTime     = websocket.StatusCode(4002)
	extCloseCodeReplaced = websocket.StatusCode(4003)
	extAppName           = "Google スライド"
	extMaxPreAuthSize    = 4 * 1024
	extMaxMessageSize    = 128 * 1024
)

type extServerMsg struct {
	Type string `json:"type"`
}

func startExtServer(t *testing.T, cfg server.ExtConfig) (*httptest.Server, *gslides.Source) {
	t.Helper()
	src := cfg.Source
	if src == nil {
		src = gslides.New(gslides.Options{})
		t.Cleanup(src.Close)
		cfg.Source = src
	}
	if cfg.Token == "" {
		cfg.Token = extTestToken
	}
	if cfg.Origin == "" {
		cfg.Origin = extAllowedOrigin
	}

	ts := httptest.NewUnstartedServer(nil)
	if cfg.Host == "" {
		cfg.Host = ts.Listener.Addr().String()
	}
	ts.Config.Handler = server.NewExt(cfg)
	ts.Start()
	t.Cleanup(ts.Close)
	return ts, src
}

func extWSURL(ts *httptest.Server, path string) string {
	return "ws" + strings.TrimPrefix(ts.URL, "http") + path
}

func dialExtWS(ctx context.Context, ts *httptest.Server, origin string) (*websocket.Conn, *http.Response, error) {
	var opts *websocket.DialOptions
	if origin != "" {
		opts = &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{origin}},
		}
	}
	return websocket.Dial(ctx, extWSURL(ts, "/ext"), opts)
}

func extWriteJSON(t *testing.T, ctx context.Context, conn *websocket.Conn, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatalf("conn.Write failed: %v", err)
	}
}

func extReadMsg(t *testing.T, ctx context.Context, conn *websocket.Conn) extServerMsg {
	t.Helper()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("conn.Read failed: %v", err)
	}
	var msg extServerMsg
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("json.Unmarshal(%q) failed: %v", string(data), err)
	}
	return msg
}

func extDialAndAuth(t *testing.T, ctx context.Context, ts *httptest.Server) *websocket.Conn {
	t.Helper()
	conn, _, err := dialExtWS(ctx, ts, extAllowedOrigin)
	if err != nil {
		t.Fatalf("dialExtWS failed: %v", err)
	}
	extWriteJSON(t, ctx, conn, map[string]any{
		"type":  "auth",
		"token": extTestToken,
	})
	msg := extReadMsg(t, ctx, conn)
	if msg.Type != "ready" {
		_ = conn.CloseNow()
		t.Fatalf("expected ready message, got %+v", msg)
	}
	return conn
}

func extSyncPing(t *testing.T, ctx context.Context, conn *websocket.Conn) {
	t.Helper()
	extWriteJSON(t, ctx, conn, map[string]any{"type": "ping"})
	msg := extReadMsg(t, ctx, conn)
	if msg.Type != "pong" {
		t.Fatalf("expected pong, got %+v", msg)
	}
}

func TestExtPathCheck(t *testing.T) {
	ts, _ := startExtServer(t, server.ExtConfig{})

	for _, path := range []string{"/", "/ws", "/ext/extra"} {
		t.Run(path, func(t *testing.T) {
			resp, err := http.Get(ts.URL + path)
			if err != nil {
				t.Fatalf("GET %s failed: %v", path, err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusNotFound {
				t.Errorf("GET %s status = %d, want %d", path, resp.StatusCode, http.StatusNotFound)
			}
		})
	}
}

func TestExtHostAndOriginCheck(t *testing.T) {
	t.Run("mismatched host returns 403", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		ts, _ := startExtServer(t, server.ExtConfig{
			Host: "127.0.0.1:1",
		})
		conn, resp, err := dialExtWS(ctx, ts, extAllowedOrigin)
		if err == nil {
			_ = conn.CloseNow()
			t.Fatal("expected dial failure for mismatched host, got nil")
		}
		if resp == nil {
			t.Fatalf("expected HTTP response, got nil (err=%v)", err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
		}
	})

	t.Run("empty allowed origin rejects all", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := gslides.New(gslides.Options{})
		t.Cleanup(src.Close)
		ts := httptest.NewUnstartedServer(nil)
		ts.Config.Handler = server.NewExt(server.ExtConfig{
			Token:  extTestToken,
			Host:   ts.Listener.Addr().String(),
			Origin: "",
			Source: src,
		})
		ts.Start()
		t.Cleanup(ts.Close)

		conn, resp, err := dialExtWS(ctx, ts, extAllowedOrigin)
		if err == nil {
			_ = conn.CloseNow()
			t.Fatal("expected dial failure when allowed origin is empty, got nil")
		}
		if resp == nil {
			t.Fatalf("expected HTTP response, got nil (err=%v)", err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
		}
	})

	ts, _ := startExtServer(t, server.ExtConfig{})

	origins := []struct {
		name   string
		origin string
		wantOK bool
	}{
		{name: "missing origin", origin: "", wantOK: false},
		{name: "https origin", origin: "https://example.com", wantOK: false},
		{name: "empty extension id", origin: "chrome-extension://", wantOK: false},
		{name: "another extension origin", origin: "chrome-extension://zzzz", wantOK: false},
		{name: "valid extension origin", origin: extAllowedOrigin, wantOK: true},
	}

	for _, tc := range origins {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			conn, resp, err := dialExtWS(ctx, ts, tc.origin)
			if tc.wantOK {
				if err != nil {
					t.Fatalf("expected dial success, got err: %v", err)
				}
				_ = conn.Close(websocket.StatusNormalClosure, "")
				return
			}

			if err == nil {
				_ = conn.CloseNow()
				t.Fatal("expected dial error for invalid origin, got nil")
			}
			if resp == nil {
				t.Fatalf("expected HTTP response, got nil (err=%v)", err)
			}
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
			}
		})
	}
}

func TestExtAuthSuccessAndFailures(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		ts, _ := startExtServer(t, server.ExtConfig{})
		conn := extDialAndAuth(t, ctx, ts)
		defer conn.Close(websocket.StatusNormalClosure, "")
	})

	t.Run("wrong token closes with 4001", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		ts, _ := startExtServer(t, server.ExtConfig{})
		conn, _, err := dialExtWS(ctx, ts, extAllowedOrigin)
		if err != nil {
			t.Fatalf("dialExtWS failed: %v", err)
		}
		defer conn.CloseNow()

		extWriteJSON(t, ctx, conn, map[string]any{
			"type":  "auth",
			"token": "wrong-token",
		})
		_, data, err := conn.Read(ctx)
		if err == nil {
			t.Fatalf("expected close error, got message: %s", string(data))
		}
		if code := websocket.CloseStatus(err); code != extCloseCodeAuth {
			t.Errorf("close code = %d, want %d (err=%v)", code, extCloseCodeAuth, err)
		}
	})

	t.Run("non-auth message before auth closes with 4001", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		ts, src := startExtServer(t, server.ExtConfig{})
		conn, _, err := dialExtWS(ctx, ts, extAllowedOrigin)
		if err != nil {
			t.Fatalf("dialExtWS failed: %v", err)
		}
		defer conn.CloseNow()

		extWriteJSON(t, ctx, conn, map[string]any{
			"type":  "state",
			"title": "Injected",
			"page":  1,
			"total": 2,
		})
		_, data, err := conn.Read(ctx)
		if err == nil {
			t.Fatalf("expected close error, got message: %s", string(data))
		}
		if code := websocket.CloseStatus(err); code != extCloseCodeAuth {
			t.Errorf("close code = %d, want %d (err=%v)", code, extCloseCodeAuth, err)
		}
		if st := src.State(); st.Page != 0 {
			t.Errorf("source state modified before auth: %+v", st)
		}
	})

	t.Run("auth timeout closes with 4002", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		ts, _ := startExtServer(t, server.ExtConfig{
			AuthTimeout: 100 * time.Millisecond,
		})
		conn, _, err := dialExtWS(ctx, ts, extAllowedOrigin)
		if err != nil {
			t.Fatalf("dialExtWS failed: %v", err)
		}
		defer conn.CloseNow()

		_, data, err := conn.Read(ctx)
		if err == nil {
			t.Fatalf("expected close error on auth timeout, got message: %s", string(data))
		}
		if code := websocket.CloseStatus(err); code != extCloseCodeTime {
			t.Errorf("close code = %d, want %d (err=%v)", code, extCloseCodeTime, err)
		}
	})
}

func TestExtPreAuthConnectionLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ts, _ := startExtServer(t, server.ExtConfig{
		AuthTimeout: 3 * time.Second,
	})

	var conns []*websocket.Conn
	defer func() {
		for _, c := range conns {
			_ = c.CloseNow()
		}
	}()

	for i := 0; i < 4; i++ {
		c, _, err := dialExtWS(ctx, ts, extAllowedOrigin)
		if err != nil {
			t.Fatalf("pre-auth dial %d failed: %v", i+1, err)
		}
		conns = append(conns, c)
	}

	// 5つ目の未認証接続は 503 で拒否される
	c5, resp, err := dialExtWS(ctx, ts, extAllowedOrigin)
	if err == nil {
		_ = c5.CloseNow()
		t.Fatal("5th pre-auth connection succeeded, want 503")
	}
	if resp == nil {
		t.Fatalf("expected HTTP response on 5th connection, got nil (err=%v)", err)
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("5th connection status = %d, want %d", resp.StatusCode, http.StatusServiceUnavailable)
	}

	// 1つを認証完了させれば枠が空き、新しい未認証接続を受け入れられる
	extWriteJSON(t, ctx, conns[0], map[string]any{
		"type":  "auth",
		"token": extTestToken,
	})
	msg := extReadMsg(t, ctx, conns[0])
	if msg.Type != "ready" {
		t.Fatalf("expected ready, got %+v", msg)
	}

	c6, _, err := dialExtWS(ctx, ts, extAllowedOrigin)
	if err != nil {
		t.Fatalf("dial after slot freed failed: %v", err)
	}
	conns = append(conns, c6)
}

func TestExtStateGonePingAndValidation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ts, src := startExtServer(t, server.ExtConfig{})
	conn := extDialAndAuth(t, ctx, ts)
	defer conn.Close(websocket.StatusNormalClosure, "")

	extWriteJSON(t, ctx, conn, map[string]any{
		"type":  "state",
		"title": "スライド2",
		"note":  "発表メモ",
		"page":  2,
		"total": 5,
	})
	extSyncPing(t, ctx, conn)

	want := source.State{
		App:   extAppName,
		Title: "スライド2",
		Note:  "発表メモ",
		Page:  2,
		Total: 5,
	}
	if got := src.State(); got != want {
		t.Fatalf("State() = %+v, want %+v", got, want)
	}

	// 不正な page / total は無視され、直前の状態が維持される
	invalidStates := []struct {
		name string
		msg  map[string]any
	}{
		{name: "negative page", msg: map[string]any{"type": "state", "title": "Bad1", "page": -1, "total": 5}},
		{name: "negative total", msg: map[string]any{"type": "state", "title": "Bad2", "page": 1, "total": -1}},
		{name: "page greater than total", msg: map[string]any{"type": "state", "title": "Bad3", "page": 6, "total": 5}},
		{name: "page zero", msg: map[string]any{"type": "state", "title": "Bad4", "page": 0, "total": 5}},
		{name: "total zero", msg: map[string]any{"type": "state", "title": "Bad5", "page": 0, "total": 0}},
		{name: "page one total zero", msg: map[string]any{"type": "state", "title": "Bad6", "page": 1, "total": 0}},
		{name: "total exceeds 10000", msg: map[string]any{"type": "state", "title": "Bad7", "page": 1, "total": 10001}},
	}
	for _, tc := range invalidStates {
		extWriteJSON(t, ctx, conn, tc.msg)
		extSyncPing(t, ctx, conn)
		if got := src.State(); got != want {
			t.Fatalf("State() after invalid state %q = %+v, want %+v", tc.name, got, want)
		}
	}

	// gone で即座にリセットされる
	extWriteJSON(t, ctx, conn, map[string]any{"type": "gone"})
	extSyncPing(t, ctx, conn)

	wantGone := source.State{App: extAppName}
	if got := src.State(); got != wantGone {
		t.Fatalf("State() after gone = %+v, want %+v", got, wantGone)
	}
}

func TestExtRuneTruncation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ts, src := startExtServer(t, server.ExtConfig{})
	conn := extDialAndAuth(t, ctx, ts)
	defer conn.Close(websocket.StatusNormalClosure, "")

	longTitle := strings.Repeat("あ", 505)
	longNote := strings.Repeat("い", 20005)
	extWriteJSON(t, ctx, conn, map[string]any{
		"type":  "state",
		"title": longTitle,
		"note":  longNote,
		"page":  1,
		"total": 2,
	})
	extSyncPing(t, ctx, conn)

	st := src.State()
	if !utf8.ValidString(st.Title) {
		t.Error("truncated Title is not valid UTF-8")
	}
	if !utf8.ValidString(st.Note) {
		t.Error("truncated Note is not valid UTF-8")
	}
	if got := utf8.RuneCountInString(st.Title); got != 500 {
		t.Errorf("Title rune count = %d, want 500", got)
	}
	if got := utf8.RuneCountInString(st.Note); got != 20000 {
		t.Errorf("Note rune count = %d, want 20000", got)
	}
}

func TestExtMessageSizeLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ts, _ := startExtServer(t, server.ExtConfig{})
	conn := extDialAndAuth(t, ctx, ts)
	defer conn.CloseNow()

	oversized := `{"type":"ping","pad":"` + strings.Repeat("a", extMaxMessageSize+100) + `"}`
	if err := conn.Write(ctx, websocket.MessageText, []byte(oversized)); err != nil {
		return
	}

	readCtx, readCancel := context.WithTimeout(ctx, 2*time.Second)
	defer readCancel()
	_, data, err := conn.Read(readCtx)
	if err == nil {
		t.Fatalf("expected disconnect after oversized message, got: %s", string(data))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("timed out waiting for disconnect after oversized message")
	}
}

func TestExtPreAuthMessageSizeLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ts, _ := startExtServer(t, server.ExtConfig{})
	conn, _, err := dialExtWS(ctx, ts, extAllowedOrigin)
	if err != nil {
		t.Fatalf("dialExtWS failed: %v", err)
	}
	defer conn.CloseNow()

	oversizedAuth := `{"type":"auth","token":"` + extTestToken + `","pad":"` + strings.Repeat("a", extMaxPreAuthSize+100) + `"}`
	if err := conn.Write(ctx, websocket.MessageText, []byte(oversizedAuth)); err != nil {
		return
	}

	readCtx, readCancel := context.WithTimeout(ctx, 2*time.Second)
	defer readCancel()
	_, data, err := conn.Read(readCtx)
	if err == nil {
		t.Fatalf("expected disconnect after oversized pre-auth message, got: %s", string(data))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("timed out waiting for disconnect after oversized pre-auth message")
	}
}

func TestExtCommandsAndDetach(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	src := gslides.New(gslides.Options{Grace: 80 * time.Millisecond})
	defer src.Close()
	ts, _ := startExtServer(t, server.ExtConfig{Source: src})

	ch, unsub := src.Subscribe()
	defer unsub()

	conn := extDialAndAuth(t, ctx, ts)
	extWriteJSON(t, ctx, conn, map[string]any{
		"type":  "state",
		"title": "S1",
		"page":  1,
		"total": 3,
	})
	extSyncPing(t, ctx, conn)
	// state 通知を消費
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for state notification")
	}

	// Next / Prev が拡張へ届く
	if err := src.Next(ctx); err != nil {
		t.Fatalf("src.Next failed: %v", err)
	}
	if msg := extReadMsg(t, ctx, conn); msg.Type != "next" {
		t.Fatalf("received %+v, want type=next", msg)
	}

	if err := src.Prev(ctx); err != nil {
		t.Fatalf("src.Prev failed: %v", err)
	}
	if msg := extReadMsg(t, ctx, conn); msg.Type != "prev" {
		t.Fatalf("received %+v, want type=prev", msg)
	}

	// 切断で detach され、Grace 後にリセットされる
	_ = conn.Close(websocket.StatusNormalClosure, "")

	select {
	case st := <-ch:
		want := source.State{App: extAppName}
		if st != want {
			t.Fatalf("state after detach grace = %+v, want %+v", st, want)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for reset after disconnect")
	}
}

func TestExtNewAuthClosesOldConnection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ts, src := startExtServer(t, server.ExtConfig{})

	conn1 := extDialAndAuth(t, ctx, ts)
	defer conn1.CloseNow()

	conn2 := extDialAndAuth(t, ctx, ts)
	defer conn2.Close(websocket.StatusNormalClosure, "")

	// 古い接続は close code 4003 で閉じられる
	readCtx, readCancel := context.WithTimeout(ctx, 2*time.Second)
	defer readCancel()
	_, data, err := conn1.Read(readCtx)
	if err == nil {
		t.Fatalf("expected old connection to close, got message: %s", string(data))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("timed out waiting for old connection to close")
	}
	if code := websocket.CloseStatus(err); code != extCloseCodeReplaced {
		t.Errorf("old connection close code = %d, want %d (err=%v)", code, extCloseCodeReplaced, err)
	}

	// 命令は新しい接続に届く
	if err := src.Next(ctx); err != nil {
		t.Fatalf("src.Next failed: %v", err)
	}
	if msg := extReadMsg(t, ctx, conn2); msg.Type != "next" {
		t.Fatalf("conn2 received %+v, want type=next", msg)
	}
}

func TestExtIdleTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ts, _ := startExtServer(t, server.ExtConfig{
		IdleTimeout: 150 * time.Millisecond,
	})
	conn := extDialAndAuth(t, ctx, ts)
	defer conn.CloseNow()

	readCtx, readCancel := context.WithTimeout(ctx, 2*time.Second)
	defer readCancel()
	_, data, err := conn.Read(readCtx)
	if err == nil {
		t.Fatalf("expected disconnect on idle timeout, got: %s", string(data))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("connection was not closed after IdleTimeout")
	}
}
