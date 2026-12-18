package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const tailscaleServeTimeout = 15 * time.Second

// findTailscale は tailscale コマンドのパスを返す。
func findTailscale() (string, error) {
	tsPath, err := exec.LookPath("tailscale")
	if err == nil {
		return tsPath, nil
	}
	if _, statErr := os.Stat(windowsTailscalePath); statErr == nil {
		return windowsTailscalePath, nil
	}
	return "", fmt.Errorf("tailscale コマンドが見つかりません: %w", err)
}

// runTailscale は tailscale コマンドを実行し、標準出力と標準エラーをまとめて返す。
func runTailscale(ctx context.Context, args ...string) ([]byte, error) {
	tsPath, err := findTailscale()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, tsPath, args...)
	hideCommandWindow(cmd)
	return cmd.CombinedOutput()
}

// ensureTailscaleServe は `tailscale serve --bg <port>` を実行して、
// Tailscale の HTTPS から手元のポートへ中継する設定を作る。
// すでに同じ設定があっても、同じ結果になるだけで害はない。
func ensureTailscaleServe(parent context.Context, port string, run func(ctx context.Context, args ...string) ([]byte, error)) error {
	if n, convErr := strconv.Atoi(port); convErr != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return fmt.Errorf("ポート番号が正しくありません: %q", port)
	}

	ctx, cancel := context.WithTimeout(parent, tailscaleServeTimeout)
	defer cancel()

	out, err := run(ctx, "serve", "--bg", port)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			err = errors.Join(ctxErr, err)
		}
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return fmt.Errorf("tailscale serve --bg %s に失敗しました: %w", port, err)
		}
		return fmt.Errorf("tailscale serve --bg %s に失敗しました: %w: %s", port, err, msg)
	}
	return nil
}
