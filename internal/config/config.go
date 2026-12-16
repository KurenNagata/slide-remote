package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	tokenRandomBytes = 32
	minTokenLength   = 32
)

// LoadOrCreateToken は指定パスから合言葉を読み込む。
// ファイルが無い、32文字未満、または renew が true のときは新しく生成して保存する。
func LoadOrCreateToken(path string, renew bool) (string, error) {
	if !renew {
		b, err := os.ReadFile(path)
		if err == nil {
			tok := strings.TrimSpace(string(b))
			if len(tok) >= minTokenLength {
				return tok, nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("read token file: %w", err)
		}
	}

	raw := make([]byte, tokenRandomBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	tok := base64.RawURLEncoding.EncodeToString(raw)

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("create token directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(tok+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write token file: %w", err)
	}
	return tok, nil
}

// BaseURLFromStatus は tailscale status --json の出力から https://<DNSName> を返す。
func BaseURLFromStatus(statusJSON []byte) (string, error) {
	var st struct {
		BackendState string `json:"BackendState"`
		Self         *struct {
			DNSName string `json:"DNSName"`
		} `json:"Self"`
	}
	if err := json.Unmarshal(statusJSON, &st); err != nil {
		return "", fmt.Errorf("parse tailscale status: %w", err)
	}
	if st.BackendState != "Running" {
		return "", fmt.Errorf("tailscale is not running (state: %q)", st.BackendState)
	}
	if st.Self == nil {
		return "", errors.New("tailscale status missing Self")
	}
	dns := strings.TrimSuffix(strings.TrimSpace(st.Self.DNSName), ".")
	if dns == "" {
		return "", errors.New("tailscale status missing DNSName")
	}
	return "https://" + dns, nil
}

// PairingURL はベース URL と合言葉からペアリング用 URL を組み立てる。
func PairingURL(base, token string) string {
	return strings.TrimRight(base, "/") + "/#t=" + token
}

// Origin はブラウザが送る Origin ヘッダーと同じ形にする。
func Origin(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	scheme, host := strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	switch scheme {
	case "https":
		host = strings.TrimSuffix(host, ":443")
	case "http":
		host = strings.TrimSuffix(host, ":80")
	}
	return scheme + "://" + host
}
