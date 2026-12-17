package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/KurenNagata/slide-remote/internal/source"
	"github.com/KurenNagata/slide-remote/internal/source/gslides"
)

const (
	extDefaultAuthTimeout = 3 * time.Second
	extDefaultIdleTimeout = 60 * time.Second
	extMaxPreAuthConns    = 4
	extMaxPreAuthBytes    = 4 * 1024
	extMaxMessageBytes    = 128 * 1024
	extMaxTotal           = 10000
	extMaxTitleRunes      = 500
	extMaxNoteRunes       = 20000
	closeCodeReplaced     = websocket.StatusCode(4003)
)

// ExtConfig は Chrome 拡張用の WebSocket サーバー設定を表す。
type ExtConfig struct {
	Token       string
	Host        string
	Origin      string
	Source      *gslides.Source
	AuthTimeout time.Duration
	IdleTimeout time.Duration
}

type extHandler struct {
	token       string
	host        string
	origin      string
	source      *gslides.Source
	authTimeout time.Duration
	idleTimeout time.Duration
	preAuthSem  chan struct{}

	mu         sync.Mutex
	activeConn *websocket.Conn
}

type extClientMessage struct {
	Type  string `json:"type"`
	Token string `json:"token,omitempty"`
	Title string `json:"title,omitempty"`
	Note  string `json:"note,omitempty"`
	Page  int    `json:"page,omitempty"`
	Total int    `json:"total,omitempty"`
}

type extServerMessage struct {
	Type string `json:"type"`
}

// NewExt は Chrome 拡張用の WebSocket エンドポイント(/ext)のみを持つ http.Handler を返す。
func NewExt(cfg ExtConfig) http.Handler {
	authTimeout := cfg.AuthTimeout
	if authTimeout <= 0 {
		authTimeout = extDefaultAuthTimeout
	}
	idleTimeout := cfg.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = extDefaultIdleTimeout
	}

	h := &extHandler{
		token:       cfg.Token,
		host:        cfg.Host,
		origin:      cfg.Origin,
		source:      cfg.Source,
		authTimeout: authTimeout,
		idleTimeout: idleTimeout,
		preAuthSem:  make(chan struct{}, extMaxPreAuthConns),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ext", h.handleExt)
	return mux
}

func (h *extHandler) handleExt(w http.ResponseWriter, r *http.Request) {
	if h.host == "" || r.Host != h.host {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}
	origin := r.Header.Get("Origin")
	if h.origin == "" || origin != h.origin {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}

	select {
	case h.preAuthSem <- struct{}{}:
	default:
		http.Error(w, "too many pending connections", http.StatusServiceUnavailable)
		return
	}

	slotHeld := true
	releaseSlot := func() {
		if slotHeld {
			slotHeld = false
			<-h.preAuthSem
		}
	}
	defer releaseSlot()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	conn.SetReadLimit(extMaxPreAuthBytes)

	authTimer := time.AfterFunc(h.authTimeout, func() {
		_ = conn.Close(closeCodeTimeout, "auth timeout")
	})
	msgType, data, err := conn.Read(r.Context())
	stopped := authTimer.Stop()
	if err != nil || !stopped {
		return
	}

	var authMsg extClientMessage
	if msgType != websocket.MessageText ||
		json.Unmarshal(data, &authMsg) != nil ||
		authMsg.Type != "auth" ||
		h.token == "" ||
		subtle.ConstantTimeCompare([]byte(authMsg.Token), []byte(h.token)) != 1 {
		_ = conn.Close(closeCodeAuth, "unauthorized")
		return
	}

	releaseSlot()
	conn.SetReadLimit(extMaxMessageBytes)

	connCtx, connCancel := context.WithCancel(r.Context())
	defer connCancel()

	var writeMu sync.Mutex
	writeJSONLocked := func(v extServerMessage) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		wctx, wcancel := context.WithTimeout(connCtx, writeTimeout)
		defer wcancel()
		return conn.Write(wctx, websocket.MessageText, b)
	}
	writeJSON := func(v extServerMessage) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return writeJSONLocked(v)
	}

	writeMu.Lock()
	h.mu.Lock()
	prev := h.activeConn
	h.activeConn = conn
	var update func(source.State)
	var gone func()
	var detach func()
	if h.source != nil {
		update, gone, detach = h.source.Attach(func(cmd string) error {
			return writeJSON(extServerMessage{Type: cmd})
		})
	}
	h.mu.Unlock()

	readyErr := writeJSONLocked(extServerMessage{Type: "ready"})
	writeMu.Unlock()

	if prev != nil {
		go func(c *websocket.Conn) {
			_ = c.Close(closeCodeReplaced, "replaced")
		}(prev)
	}

	defer func() {
		h.mu.Lock()
		if h.activeConn == conn {
			h.activeConn = nil
		}
		h.mu.Unlock()
		if detach != nil {
			detach()
		}
	}()

	if readyErr != nil {
		return
	}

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

		var msg extClientMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}

		switch msg.Type {
		case "state":
			if msg.Page < 1 || msg.Total < 1 || msg.Page > msg.Total || msg.Total > extMaxTotal {
				continue
			}
			if update != nil {
				update(source.State{
					Title: truncateRunes(msg.Title, extMaxTitleRunes),
					Note:  truncateRunes(msg.Note, extMaxNoteRunes),
					Page:  msg.Page,
					Total: msg.Total,
				})
			}
		case "gone":
			if gone != nil {
				gone()
			}
		case "ping":
			if err := writeJSON(extServerMessage{Type: "pong"}); err != nil {
				return
			}
		}
	}
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	count := 0
	for i := range s {
		if count == max {
			return s[:i]
		}
		count++
	}
	return s
}
