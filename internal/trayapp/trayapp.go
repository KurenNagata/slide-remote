package trayapp

import (
	"context"
	"strings"
	"time"

	"github.com/KurenNagata/slide-remote/internal/source"
)

const (
	initialBackoff = 2 * time.Second
	maxBackoff     = 30 * time.Second
)

// StatusText は現在のスライド状態に応じた表示文言を返す。
func StatusText(st source.State) string {
	if st.Page > 0 {
		if strings.TrimSpace(st.App) == "" {
			return "発表中"
		}
		return "発表中: " + st.App
	}
	return "発表していません"
}

// WaitForBaseURL は detect が成功するまで再試行する。
func WaitForBaseURL(ctx context.Context, detect func() (string, error), wait func(context.Context, time.Duration) error) (string, error) {
	delay := initialBackoff
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		url, err := detect()
		if err == nil {
			return url, nil
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if err := wait(ctx, delay); err != nil {
			return "", err
		}
		delay *= 2
		if delay > maxBackoff {
			delay = maxBackoff
		}
	}
}
