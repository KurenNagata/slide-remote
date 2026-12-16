package server

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/KurenNagata/slide-remote/internal/source"
)

//go:embed web
var webFS embed.FS

const (
	defaultAuthTimeout = 5 * time.Second
	defaultIdleTimeout = 30 * time.Second
	writeTimeout       = 5 * time.Second
	maxMessageBytes    = 4096
	closeCodeAuth      = websocket.StatusCode(4001)
	closeCodeTimeout   = websocket.StatusCode(4002)
)

// Config は HTTP / WebSocket サーバーの設定を表す。
type Config struct {
	Token          string
	AllowedOrigins []string
	Source         source.Source
	AuthTimeout    time.Duration
	IdleTimeout    time.Duration
}

type handler struct {
	token          string
	allowedOrigins map[string]struct{}
	source         source.Source
	authTimeout    time.Duration
	idleTimeout    time.Duration
}

type clientMessage struct {
	Type  string `json:"type"`
	Token string `json:"token,omitempty"`
	ID    int    `json:"id,omitempty"`
}

type serverMessage struct {
	Type  string        `json:"type"`
	State *source.State `json:"state,omitempty"`
	ID    int           `json:"id,omitempty"`
	Error string        `json:"error,omitempty"`
}

// New は静的ファイル配信と WebSocket エンドポイント(/ws)を持つ http.Handler を返す。
func New(cfg Config) http.Handler {
	allowed := make(map[string]struct{}, len(cfg.AllowedOrigins))
	for _, o := range cfg.AllowedOrigins {
		if o != "" {
			allowed[o] = struct{}{}
		}
	}

	authTimeout := cfg.AuthTimeout
	if authTimeout <= 0 {
		authTimeout = defaultAuthTimeout
	}
	idleTimeout := cfg.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = defaultIdleTimeout
	}

	h := &handler{
		token:          cfg.Token,
		allowedOrigins: allowed,
		source:         cfg.Source,
		authTimeout:    authTimeout,
		idleTimeout:    idleTimeout,
	}

	subFS, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", h.handleWS)
	mux.Handle("/", http.FileServer(http.FS(subFS)))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		mux.ServeHTTP(w, r)
	})
}

func (h *handler) handleWS(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if _, ok := h.allowedOrigins[origin]; !ok {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	conn.SetReadLimit(maxMessageBytes)

	authTimer := time.AfterFunc(h.authTimeout, func() {
		_ = conn.Close(closeCodeTimeout, "auth timeout")
	})
	msgType, data, err := conn.Read(r.Context())
	stopped := authTimer.Stop()
	if err != nil || !stopped {
		return
	}

	var authMsg clientMessage
	if msgType != websocket.MessageText ||
		json.Unmarshal(data, &authMsg) != nil ||
		authMsg.Type != "auth" ||
		h.token == "" ||
		subtle.ConstantTimeCompare([]byte(authMsg.Token), []byte(h.token)) != 1 {
		_ = conn.Close(closeCodeAuth, "unauthorized")
		return
	}

	connCtx, connCancel := context.WithCancel(r.Context())
	defer connCancel()

	var writeMu sync.Mutex
	writeJSON := func(v serverMessage) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		wctx, wcancel := context.WithTimeout(connCtx, writeTimeout)
		defer wcancel()
		return conn.Write(wctx, websocket.MessageText, b)
	}

	subCh, unsub := h.source.Subscribe()
	defer unsub()

	initial := h.source.State()
	if err := writeJSON(serverMessage{Type: "state", State: &initial}); err != nil {
		return
	}

	go func() {
		for {
			select {
			case <-connCtx.Done():
				return
			case st, ok := <-subCh:
				if !ok {
					return
				}
				stCopy := st
				if err := writeJSON(serverMessage{Type: "state", State: &stCopy}); err != nil {
					connCancel()
					return
				}
			}
		}
	}()

	for {
		idleTimer := time.AfterFunc(h.idleTimeout, func() {
			_ = conn.Close(websocket.StatusNormalClosure, "idle timeout")
		})
		msgType, data, err := conn.Read(connCtx)
		stopped := idleTimer.Stop()
		if err != nil || !stopped {
			return
		}
		if msgType != websocket.MessageText {
			continue
		}
		var msg clientMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}

		switch msg.Type {
		case "next":
			if err := h.source.Next(connCtx); err != nil {
				_ = writeJSON(serverMessage{Type: "error", Error: err.Error()})
			}
		case "prev":
			if err := h.source.Prev(connCtx); err != nil {
				_ = writeJSON(serverMessage{Type: "error", Error: err.Error()})
			}
		case "ping":
			if err := writeJSON(serverMessage{Type: "pong", ID: msg.ID}); err != nil {
				return
			}
		}
	}
}
