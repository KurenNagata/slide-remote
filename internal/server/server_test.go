package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/KurenNagata/slide-remote/internal/server"
	"github.com/KurenNagata/slide-remote/internal/source"
)

const (
	testToken     = "test-secret-token-1234567890abcdef"
	allowedOrigin = "https://my-pc.tail1234.ts.net"
	closeCodeAuth = websocket.StatusCode(4001)
	// 時間切れは合言葉の誤りではないので、端末が再接続できる別のコードにする
	closeCodeAuthTimeout = websocket.StatusCode(4002)
)

type stubSource struct {
	mu        sync.Mutex
	state     source.State
	subs      map[int]chan source.State
	nextID    int
	nextCalls int
	prevCalls int
}

func newStubSource() *stubSource {
	return &stubSource{
		state: source.State{
			App:   "テスト",
			Title: "スライド1",
			Note:  "ノート1",
			Page:  1,
			Total: 4,
		},
		subs: make(map[int]chan source.State),
	}
}

func (s *stubSource) State() source.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *stubSource) Next(ctx context.Context) error {
	s.mu.Lock()
	s.nextCalls++
	if s.state.Page < s.state.Total {
		s.state.Page++
		s.notifyLocked(s.state)
	}
	s.mu.Unlock()
	return nil
}

func (s *stubSource) Prev(ctx context.Context) error {
	s.mu.Lock()
	s.prevCalls++
	if s.state.Page > 1 {
		s.state.Page--
		s.notifyLocked(s.state)
	}
	s.mu.Unlock()
	return nil
}

func (s *stubSource) SetState(st source.State) {
	s.mu.Lock()
	s.state = st
	s.notifyLocked(st)
	s.mu.Unlock()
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

func (s *stubSource) notifyLocked(st source.State) {
	for _, ch := range s.subs {
		select {
		case <-ch:
		default:
		}
		ch <- st
	}
}

func (s *stubSource) calls() (next, prev int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nextCalls, s.prevCalls
}

type serverMessage struct {
	Type  string        `json:"type"`
	State *source.State `json:"state,omitempty"`
	ID    int           `json:"id,omitempty"`
}

func wsURL(ts *httptest.Server) string {
	return "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
}

func dialWS(ctx context.Context, ts *httptest.Server, origin string) (*websocket.Conn, *http.Response, error) {
	var opts *websocket.DialOptions
	if origin != "" {
		opts = &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{origin}},
		}
	}
	return websocket.Dial(ctx, wsURL(ts), opts)
}

func writeJSON(t *testing.T, ctx context.Context, conn *websocket.Conn, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatalf("conn.Write failed: %v", err)
	}
}

func readServerMessage(t *testing.T, ctx context.Context, conn *websocket.Conn) serverMessage {
	t.Helper()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("conn.Read failed: %v", err)
	}
	var msg serverMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("json.Unmarshal(%q) failed: %v", string(data), err)
	}
	return msg
}

func dialAndAuth(t *testing.T, ctx context.Context, ts *httptest.Server) (*websocket.Conn, source.State) {
	t.Helper()
	conn, _, err := dialWS(ctx, ts, allowedOrigin)
	if err != nil {
		t.Fatalf("dialWS failed: %v", err)
	}
	writeJSON(t, ctx, conn, map[string]any{
		"type":  "auth",
		"token": testToken,
	})
	msg := readServerMessage(t, ctx, conn)
	if msg.Type != "state" || msg.State == nil {
		t.Fatalf("expected initial state message, got %+v", msg)
	}
	return conn, *msg.State
}

func TestStaticAndCSP(t *testing.T) {
	src := newStubSource()
	ts := httptest.NewServer(server.New(server.Config{
		Token:          testToken,
		AllowedOrigins: []string{allowedOrigin},
		Source:         src,
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET / failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET / status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if got := resp.Header.Get("Content-Security-Policy"); got != "default-src 'self'" {
		t.Errorf("GET / Content-Security-Policy = %q, want %q", got, "default-src 'self'")
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading GET / body failed: %v", err)
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		t.Error("GET / returned empty body")
	}

	// 存在しないパスでも CSP が付くこと
	resp404, err := http.Get(ts.URL + "/does-not-exist")
	if err != nil {
		t.Fatalf("GET /does-not-exist failed: %v", err)
	}
	defer resp404.Body.Close()

	if got := resp404.Header.Get("Content-Security-Policy"); got != "default-src 'self'" {
		t.Errorf("404 Content-Security-Policy = %q, want %q", got, "default-src 'self'")
	}
}

func TestWSOriginCheck(t *testing.T) {
	src := newStubSource()
	ts := httptest.NewServer(server.New(server.Config{
		Token:          testToken,
		AllowedOrigins: []string{allowedOrigin},
		Source:         src,
	}))
	defer ts.Close()

	tests := []struct {
		name   string
		origin string
		wantOK bool
	}{
		{name: "missing origin", origin: "", wantOK: false},
		{name: "unlisted origin", origin: "https://evil.example", wantOK: false},
		{name: "prefix spoof origin", origin: allowedOrigin + ".evil.example", wantOK: false},
		{name: "trailing slash mismatch", origin: allowedOrigin + "/", wantOK: false},
		{name: "exact match", origin: allowedOrigin, wantOK: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			conn, resp, err := dialWS(ctx, ts, tc.origin)
			if tc.wantOK {
				if err != nil {
					t.Fatalf("expected dial success, got error: %v", err)
				}
				_ = conn.Close(websocket.StatusNormalClosure, "")
				return
			}

			if err == nil {
				_ = conn.CloseNow()
				t.Fatal("expected dial error for rejected origin, got nil")
			}
			if resp == nil {
				t.Fatalf("expected HTTP response on rejected origin, got nil (err=%v)", err)
			}
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
			}
			if got := resp.Header.Get("Content-Security-Policy"); got != "default-src 'self'" {
				t.Errorf("Content-Security-Policy = %q, want %q", got, "default-src 'self'")
			}
		})
	}
}

func TestWSAuthSuccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	src := newStubSource()
	ts := httptest.NewServer(server.New(server.Config{
		Token:          testToken,
		AllowedOrigins: []string{allowedOrigin},
		Source:         src,
	}))
	defer ts.Close()

	conn, gotState := dialAndAuth(t, ctx, ts)
	defer conn.Close(websocket.StatusNormalClosure, "")

	want := src.State()
	if gotState != want {
		t.Errorf("initial state = %+v, want %+v", gotState, want)
	}
}

func TestWSAuthFailures(t *testing.T) {
	t.Run("wrong token", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := newStubSource()
		ts := httptest.NewServer(server.New(server.Config{
			Token:          testToken,
			AllowedOrigins: []string{allowedOrigin},
			Source:         src,
		}))
		defer ts.Close()

		conn, _, err := dialWS(ctx, ts, allowedOrigin)
		if err != nil {
			t.Fatalf("dialWS failed: %v", err)
		}
		defer conn.CloseNow()

		writeJSON(t, ctx, conn, map[string]any{
			"type":  "auth",
			"token": "wrong-token",
		})

		_, data, err := conn.Read(ctx)
		if err == nil {
			t.Fatalf("expected close error, but received message: %s", string(data))
		}
		if code := websocket.CloseStatus(err); code != closeCodeAuth {
			t.Errorf("close code = %d, want %d (err=%v)", code, closeCodeAuth, err)
		}
	})

	t.Run("non-auth command before auth", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := newStubSource()
		ts := httptest.NewServer(server.New(server.Config{
			Token:          testToken,
			AllowedOrigins: []string{allowedOrigin},
			Source:         src,
		}))
		defer ts.Close()

		conn, _, err := dialWS(ctx, ts, allowedOrigin)
		if err != nil {
			t.Fatalf("dialWS failed: %v", err)
		}
		defer conn.CloseNow()

		writeJSON(t, ctx, conn, map[string]any{"type": "next"})

		_, data, err := conn.Read(ctx)
		if err == nil {
			t.Fatalf("expected close error, but received message: %s", string(data))
		}
		if code := websocket.CloseStatus(err); code != closeCodeAuth {
			t.Errorf("close code = %d, want %d (err=%v)", code, closeCodeAuth, err)
		}

		nextCalls, prevCalls := src.calls()
		if nextCalls != 0 || prevCalls != 0 {
			t.Errorf("source commands executed before auth: next=%d, prev=%d", nextCalls, prevCalls)
		}
	})

	t.Run("auth timeout", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := newStubSource()
		ts := httptest.NewServer(server.New(server.Config{
			Token:          testToken,
			AllowedOrigins: []string{allowedOrigin},
			Source:         src,
			AuthTimeout:    100 * time.Millisecond,
		}))
		defer ts.Close()

		conn, _, err := dialWS(ctx, ts, allowedOrigin)
		if err != nil {
			t.Fatalf("dialWS failed: %v", err)
		}
		defer conn.CloseNow()

		_, data, err := conn.Read(ctx)
		if err == nil {
			t.Fatalf("expected close error on auth timeout, but received message: %s", string(data))
		}
		if code := websocket.CloseStatus(err); code != closeCodeAuthTimeout {
			t.Errorf("close code = %d, want %d (err=%v)", code, closeCodeAuthTimeout, err)
		}
	})
}

func TestWSAuthenticatedCommands(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	src := newStubSource()
	ts := httptest.NewServer(server.New(server.Config{
		Token:          testToken,
		AllowedOrigins: []string{allowedOrigin},
		Source:         src,
	}))
	defer ts.Close()

	conn, _ := dialAndAuth(t, ctx, ts)
	defer conn.Close(websocket.StatusNormalClosure, "")

	// next
	writeJSON(t, ctx, conn, map[string]any{"type": "next"})
	msg := readServerMessage(t, ctx, conn)
	if msg.Type != "state" || msg.State == nil || msg.State.Page != 2 {
		t.Fatalf("after next: got %+v, want state with Page=2", msg)
	}

	// prev
	writeJSON(t, ctx, conn, map[string]any{"type": "prev"})
	msg = readServerMessage(t, ctx, conn)
	if msg.Type != "state" || msg.State == nil || msg.State.Page != 1 {
		t.Fatalf("after prev: got %+v, want state with Page=1", msg)
	}

	// ping -> pong
	writeJSON(t, ctx, conn, map[string]any{"type": "ping", "id": 42})
	msg = readServerMessage(t, ctx, conn)
	if msg.Type != "pong" || msg.ID != 42 {
		t.Fatalf("after ping: got %+v, want pong with ID=42", msg)
	}

	// 未知の type は無視され、接続は維持される
	writeJSON(t, ctx, conn, map[string]any{"type": "unknown", "extra": "ignored"})
	writeJSON(t, ctx, conn, map[string]any{"type": "ping", "id": 99})
	msg = readServerMessage(t, ctx, conn)
	if msg.Type != "pong" || msg.ID != 99 {
		t.Fatalf("after unknown+ping: got %+v, want pong with ID=99", msg)
	}
}

func TestWSBroadcastToAuthenticatedClientsOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	src := newStubSource()
	ts := httptest.NewServer(server.New(server.Config{
		Token:          testToken,
		AllowedOrigins: []string{allowedOrigin},
		Source:         src,
		AuthTimeout:    2 * time.Second,
	}))
	defer ts.Close()

	conn1, _ := dialAndAuth(t, ctx, ts)
	defer conn1.Close(websocket.StatusNormalClosure, "")

	conn2, _ := dialAndAuth(t, ctx, ts)
	defer conn2.Close(websocket.StatusNormalClosure, "")

	unauthed, _, err := dialWS(ctx, ts, allowedOrigin)
	if err != nil {
		t.Fatalf("dialWS(unauthed) failed: %v", err)
	}
	defer unauthed.CloseNow()

	// conn1 から next -> 認証済みの両方に届く
	writeJSON(t, ctx, conn1, map[string]any{"type": "next"})
	for i, c := range []*websocket.Conn{conn1, conn2} {
		msg := readServerMessage(t, ctx, c)
		if msg.Type != "state" || msg.State == nil || msg.State.Page != 2 {
			t.Fatalf("client %d got %+v, want state with Page=2", i+1, msg)
		}
	}

	// 外部からの状態変化 -> 認証済みの両方に届く
	external := source.State{
		App:   "テスト",
		Title: "スライド3",
		Note:  "外部更新",
		Page:  3,
		Total: 4,
	}
	src.SetState(external)
	for i, c := range []*websocket.Conn{conn1, conn2} {
		msg := readServerMessage(t, ctx, c)
		if msg.Type != "state" || msg.State == nil || *msg.State != external {
			t.Fatalf("client %d got %+v, want %+v", i+1, msg, external)
		}
	}

	// 未認証クライアントには state が届かない
	readCtx, readCancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer readCancel()
	_, data, err := unauthed.Read(readCtx)
	if err == nil {
		t.Fatalf("unauthenticated client received unexpected message: %s", string(data))
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded on unauthenticated read, got: %v", err)
	}
}

func TestWSMessageSizeLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	src := newStubSource()
	ts := httptest.NewServer(server.New(server.Config{
		Token:          testToken,
		AllowedOrigins: []string{allowedOrigin},
		Source:         src,
	}))
	defer ts.Close()

	conn, _ := dialAndAuth(t, ctx, ts)
	defer conn.CloseNow()

	// 4096バイトを超えるメッセージを送ると切断される
	oversized := `{"type":"ping","pad":"` + strings.Repeat("a", 4100) + `"}`
	if err := conn.Write(ctx, websocket.MessageText, []byte(oversized)); err != nil {
		// 送信途中で既に切断される場合も許容
		return
	}

	readCtx, readCancel := context.WithTimeout(ctx, 2*time.Second)
	defer readCancel()
	_, data, err := conn.Read(readCtx)
	if err == nil {
		t.Fatalf("expected disconnect after oversized message, but received: %s", string(data))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("timed out waiting for disconnect after oversized message")
	}
}

func TestWSIdleTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	src := newStubSource()
	ts := httptest.NewServer(server.New(server.Config{
		Token:          testToken,
		AllowedOrigins: []string{allowedOrigin},
		Source:         src,
		IdleTimeout:    150 * time.Millisecond,
	}))
	defer ts.Close()

	conn, _ := dialAndAuth(t, ctx, ts)
	defer conn.CloseNow()

	readCtx, readCancel := context.WithTimeout(ctx, 2*time.Second)
	defer readCancel()
	_, data, err := conn.Read(readCtx)
	if err == nil {
		t.Fatalf("expected disconnect on idle timeout, but received: %s", string(data))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("connection was not closed after IdleTimeout")
	}
}

func TestWSIdleTimeoutResetByPing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	src := newStubSource()
	ts := httptest.NewServer(server.New(server.Config{
		Token:          testToken,
		AllowedOrigins: []string{allowedOrigin},
		Source:         src,
		IdleTimeout:    200 * time.Millisecond,
	}))
	defer ts.Close()

	conn, _ := dialAndAuth(t, ctx, ts)
	defer conn.Close(websocket.StatusNormalClosure, "")

	for i := 1; i <= 4; i++ {
		time.Sleep(70 * time.Millisecond)
		writeJSON(t, ctx, conn, map[string]any{"type": "ping", "id": i})
		msg := readServerMessage(t, ctx, conn)
		if msg.Type != "pong" || msg.ID != i {
			t.Fatalf("ping %d: got %+v, want pong with ID=%d", i, msg, i)
		}
	}
}
