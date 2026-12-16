package config_test

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KurenNagata/slide-remote/internal/config"
)

func assertValidGeneratedToken(t *testing.T, tok string) {
	t.Helper()
	if strings.Contains(tok, "=") {
		t.Errorf("token %q must not contain base64 padding", tok)
	}
	raw, err := base64.RawURLEncoding.DecodeString(tok)
	if err != nil {
		t.Fatalf("token %q is not valid base64url (no padding): %v", tok, err)
	}
	if len(raw) != 32 {
		t.Errorf("decoded token length = %d bytes, want 32", len(raw))
	}
}

func TestLoadOrCreateTokenCreatesAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "dir", "token")

	tok, err := config.LoadOrCreateToken(path, false)
	if err != nil {
		t.Fatalf("LoadOrCreateToken failed: %v", err)
	}
	assertValidGeneratedToken(t, tok)

	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading saved token file failed: %v", err)
	}
	if got := strings.TrimSpace(string(saved)); got != tok {
		t.Errorf("saved token = %q, want %q", got, tok)
	}

	// 2回目は同じトークンを返す
	tok2, err := config.LoadOrCreateToken(path, false)
	if err != nil {
		t.Fatalf("second LoadOrCreateToken failed: %v", err)
	}
	if tok2 != tok {
		t.Errorf("second LoadOrCreateToken = %q, want %q", tok2, tok)
	}
}

func TestLoadOrCreateTokenTrimsWhitespace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	existing := strings.Repeat("a", 43)
	if err := os.WriteFile(path, []byte("  "+existing+" \r\n"), 0o600); err != nil {
		t.Fatalf("os.WriteFile failed: %v", err)
	}

	got, err := config.LoadOrCreateToken(path, false)
	if err != nil {
		t.Fatalf("LoadOrCreateToken failed: %v", err)
	}
	if got != existing {
		t.Errorf("LoadOrCreateToken = %q, want %q", got, existing)
	}
}

func TestLoadOrCreateTokenRenew(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")

	tok1, err := config.LoadOrCreateToken(path, false)
	if err != nil {
		t.Fatalf("initial LoadOrCreateToken failed: %v", err)
	}

	tok2, err := config.LoadOrCreateToken(path, true)
	if err != nil {
		t.Fatalf("renew LoadOrCreateToken failed: %v", err)
	}
	assertValidGeneratedToken(t, tok2)
	if tok2 == tok1 {
		t.Error("renew returned the same token as before")
	}

	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading renewed token file failed: %v", err)
	}
	if got := strings.TrimSpace(string(saved)); got != tok2 {
		t.Errorf("saved token after renew = %q, want %q", got, tok2)
	}
}

func TestLoadOrCreateTokenRegeneratesWhenTooShort(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	short := strings.Repeat("x", 31)
	if err := os.WriteFile(path, []byte(short+"\n"), 0o600); err != nil {
		t.Fatalf("os.WriteFile failed: %v", err)
	}

	got, err := config.LoadOrCreateToken(path, false)
	if err != nil {
		t.Fatalf("LoadOrCreateToken failed: %v", err)
	}
	assertValidGeneratedToken(t, got)
	if got == short {
		t.Error("expected short token to be regenerated")
	}

	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading regenerated token file failed: %v", err)
	}
	if strings.TrimSpace(string(saved)) != got {
		t.Errorf("saved token = %q, want %q", strings.TrimSpace(string(saved)), got)
	}
}

func TestBaseURLFromStatus(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{
			name:  "running with trailing dot",
			input: `{"BackendState":"Running","Self":{"DNSName":"my-pc.tail1234.ts.net."}}`,
			want:  "https://my-pc.tail1234.ts.net",
		},
		{
			name:  "running without trailing dot",
			input: `{"BackendState":"Running","Self":{"DNSName":"my-pc.tail1234.ts.net"}}`,
			want:  "https://my-pc.tail1234.ts.net",
		},
		{
			name:    "backend stopped",
			input:   `{"BackendState":"Stopped","Self":{"DNSName":"my-pc.tail1234.ts.net."}}`,
			wantErr: true,
		},
		{
			name:    "backend needs login",
			input:   `{"BackendState":"NeedsLogin","Self":{"DNSName":"my-pc.tail1234.ts.net."}}`,
			wantErr: true,
		},
		{
			name:    "empty backend state",
			input:   `{"BackendState":"","Self":{"DNSName":"my-pc.tail1234.ts.net."}}`,
			wantErr: true,
		},
		{
			name:    "empty dns name",
			input:   `{"BackendState":"Running","Self":{"DNSName":""}}`,
			wantErr: true,
		},
		{
			name:    "only dot dns name",
			input:   `{"BackendState":"Running","Self":{"DNSName":"."}}`,
			wantErr: true,
		},
		{
			name:    "missing self",
			input:   `{"BackendState":"Running"}`,
			wantErr: true,
		},
		{
			name:    "invalid json",
			input:   `{invalid`,
			wantErr: true,
		},
		{
			name:    "empty input",
			input:   ``,
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := config.BaseURLFromStatus([]byte(tc.input))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (result=%q)", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("BaseURLFromStatus = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPairingURL(t *testing.T) {
	tests := []struct {
		name  string
		base  string
		token string
		want  string
	}{
		{
			name:  "without trailing slash",
			base:  "https://my-pc.tail1234.ts.net",
			token: "abc123",
			want:  "https://my-pc.tail1234.ts.net/#t=abc123",
		},
		{
			name:  "with trailing slash",
			base:  "https://my-pc.tail1234.ts.net/",
			token: "abc123",
			want:  "https://my-pc.tail1234.ts.net/#t=abc123",
		},
		{
			name:  "localhost with trailing slash",
			base:  "http://127.0.0.1:8765/",
			token: "tok_XYZ-9",
			want:  "http://127.0.0.1:8765/#t=tok_XYZ-9",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := config.PairingURL(tc.base, tc.token)
			if got != tc.want {
				t.Errorf("PairingURL(%q, %q) = %q, want %q", tc.base, tc.token, got, tc.want)
			}
		})
	}
}

func TestOrigin(t *testing.T) {
	tests := []struct{ in, want string }{
		{"https://My-PC.Tail1234.ts.net", "https://my-pc.tail1234.ts.net"},
		{"https://my-pc.ts.net:443/", "https://my-pc.ts.net"},
		{"http://127.0.0.1:80", "http://127.0.0.1"},
		{"https://my-pc.ts.net:8443", "https://my-pc.ts.net:8443"},
		{"my-pc.ts.net", ""},
		{"", ""},
	}
	for _, tc := range tests {
		if got := config.Origin(tc.in); got != tc.want {
			t.Errorf("Origin(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
