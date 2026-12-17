package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotatingLogWriterKeepsPreviousRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.log")
	for _, line := range []string{"first\n", "second\n"} {
		w, err := newRotatingLogWriter(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
		_ = w.Close()
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "first\nsecond\n" {
		t.Errorf("log = %q", got)
	}
}

func TestRotatingLogWriterStaysUnderLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", maxLogBytes)), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := newRotatingLogWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Write([]byte("new\n")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new\n" {
		t.Errorf("len(log) = %d", len(got))
	}
}

func TestIsUnderInstallDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	dir := filepath.Join(root, "Programs", "slide-remote")
	tests := []struct {
		path string
		want bool
	}{
		{filepath.Join(dir, "slide-remote.exe"), true},
		{strings.ToUpper(filepath.Join(dir, "slide-remote.exe")), true},
		{filepath.Join(dir, "slide-remote.exe.old"), false},
		{filepath.Join(dir, "sub", "slide-remote.exe"), false},
		{filepath.Join(root, "Programs", "slide-remote-evil", "slide-remote.exe"), false},
		{"", false},
	}
	for _, tt := range tests {
		if got := isUnderInstallDir(tt.path); got != tt.want {
			t.Errorf("isUnderInstallDir(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}
