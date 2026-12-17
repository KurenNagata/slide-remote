package trayapp

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/KurenNagata/slide-remote/internal/source"
)

func TestStatusText(t *testing.T) {
	tests := []struct {
		name  string
		state source.State
		want  string
	}{
		{
			name:  "presenting powerpoint",
			state: source.State{App: "PowerPoint", Page: 1, Total: 5},
			want:  "発表中: PowerPoint",
		},
		{
			name:  "presenting google slides",
			state: source.State{App: "Google スライド", Page: 3, Total: 10},
			want:  "発表中: Google スライド",
		},
		{
			name:  "not presenting page zero",
			state: source.State{App: "PowerPoint", Page: 0, Total: 5},
			want:  "発表していません",
		},
		{
			name:  "empty state",
			state: source.State{},
			want:  "発表していません",
		},
		{
			name:  "negative page",
			state: source.State{App: "PowerPoint", Page: -1},
			want:  "発表していません",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := StatusText(tt.state); got != tt.want {
				t.Errorf("StatusText(%+v) = %q, want %q", tt.state, got, tt.want)
			}
		})
	}
}

func TestWaitForBaseURL_ImmediateSuccess(t *testing.T) {
	detectCalls := 0
	waitCalls := 0

	got, err := WaitForBaseURL(
		context.Background(),
		func() (string, error) {
			detectCalls++
			return "http://192.168.1.10:8765", nil
		},
		func(ctx context.Context, d time.Duration) error {
			waitCalls++
			return nil
		},
	)
	if err != nil {
		t.Fatalf("WaitForBaseURL() error = %v, want nil", err)
	}
	if got != "http://192.168.1.10:8765" {
		t.Errorf("WaitForBaseURL() = %q, want %q", got, "http://192.168.1.10:8765")
	}
	if detectCalls != 1 {
		t.Errorf("detectCalls = %d, want 1", detectCalls)
	}
	if waitCalls != 0 {
		t.Errorf("waitCalls = %d, want 0", waitCalls)
	}
}

func TestWaitForBaseURL_BackoffSchedule(t *testing.T) {
	detectCalls := 0
	var waited []time.Duration

	got, err := WaitForBaseURL(
		context.Background(),
		func() (string, error) {
			detectCalls++
			if detectCalls <= 7 {
				return "", errors.New("network unavailable")
			}
			return "http://10.0.0.5:8765", nil
		},
		func(ctx context.Context, d time.Duration) error {
			waited = append(waited, d)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("WaitForBaseURL() error = %v, want nil", err)
	}
	if got != "http://10.0.0.5:8765" {
		t.Errorf("WaitForBaseURL() = %q, want %q", got, "http://10.0.0.5:8765")
	}
	if detectCalls != 8 {
		t.Errorf("detectCalls = %d, want 8", detectCalls)
	}

	wantWaited := []time.Duration{
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
		16 * time.Second,
		30 * time.Second,
		30 * time.Second,
		30 * time.Second,
	}
	if !slices.Equal(waited, wantWaited) {
		t.Errorf("waited = %v, want %v", waited, wantWaited)
	}
}

func TestWaitForBaseURL_WaitError(t *testing.T) {
	wantErr := errors.New("wait aborted")
	detectCalls := 0
	waitCalls := 0

	got, err := WaitForBaseURL(
		context.Background(),
		func() (string, error) {
			detectCalls++
			return "", errors.New("not ready")
		},
		func(ctx context.Context, d time.Duration) error {
			waitCalls++
			if waitCalls == 2 {
				return wantErr
			}
			return nil
		},
	)
	if !errors.Is(err, wantErr) {
		t.Fatalf("WaitForBaseURL() error = %v, want %v", err, wantErr)
	}
	if got != "" {
		t.Errorf("WaitForBaseURL() = %q, want empty string", got)
	}
	if detectCalls != 2 {
		t.Errorf("detectCalls = %d, want 2", detectCalls)
	}
	if waitCalls != 2 {
		t.Errorf("waitCalls = %d, want 2", waitCalls)
	}
}

func TestWaitForBaseURL_ContextCanceledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	got, err := WaitForBaseURL(
		ctx,
		func() (string, error) {
			return "", errors.New("not ready")
		},
		func(ctx context.Context, d time.Duration) error {
			return ctx.Err()
		},
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("WaitForBaseURL() error = %v, want %v", err, context.Canceled)
	}
	if got != "" {
		t.Errorf("WaitForBaseURL() = %q, want empty string", got)
	}
}

func TestWaitForBaseURL_ContextCanceledDuringRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	detectCalls := 0
	got, err := WaitForBaseURL(
		ctx,
		func() (string, error) {
			detectCalls++
			if detectCalls == 2 {
				cancel()
			}
			return "", errors.New("not ready")
		},
		func(ctx context.Context, d time.Duration) error {
			return nil
		},
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("WaitForBaseURL() error = %v, want %v", err, context.Canceled)
	}
	if got != "" {
		t.Errorf("WaitForBaseURL() = %q, want empty string", got)
	}
	if detectCalls != 2 {
		t.Errorf("detectCalls = %d, want 2", detectCalls)
	}
}

func TestStatusTextWithoutAppName(t *testing.T) {
	if got := StatusText(source.State{Page: 1}); got != "発表中" {
		t.Errorf("StatusText = %q, want %q", got, "発表中")
	}
}
