package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/KurenNagata/slide-remote/internal/config"
	"github.com/KurenNagata/slide-remote/internal/server"
	"github.com/KurenNagata/slide-remote/internal/source"
	"github.com/KurenNagata/slide-remote/internal/source/gslides"
	"github.com/KurenNagata/slide-remote/internal/source/multi"
	"github.com/KurenNagata/slide-remote/internal/source/powerpoint"
)

const (
	defaultAddr          = "127.0.0.1:8765"
	defaultExtAddr       = "127.0.0.1:8766"
	extAllowedOrigin     = "chrome-extension://jodmbjdjddlinebmaohjgdbmikajlcah"
	tailscaleTimeout     = 5 * time.Second
	windowsTailscalePath = `C:\Program Files\Tailscale\tailscale.exe`
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "エラー: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", defaultAddr, "待ち受けアドレス")
	extAddr := flag.String("ext-addr", defaultExtAddr, "Chrome 拡張用の待ち受けアドレス")
	baseURLFlag := flag.String("url", "", "QR のベース URL を上書き")
	newToken := flag.Bool("new-token", false, "合言葉（拡張用を含む）を新しく作り直す")
	qrImage := flag.Bool("qr-image", false, "QR コードを PNG で書き出して既定のビューアで開く")
	sourceFlag := flag.String("source", "auto", "スライドの取得元 (auto, powerpoint, gslides, fake)")
	flag.Parse()

	switch *sourceFlag {
	case "auto", "powerpoint", "gslides", "fake":
	default:
		return fmt.Errorf("不明な -source 指定です: %q (auto, powerpoint, gslides, fake のいずれかを指定してください)", *sourceFlag)
	}

	useExt := *sourceFlag == "auto" || *sourceFlag == "gslides"
	if useExt {
		extHost, extPortStr, err := net.SplitHostPort(*extAddr)
		if err != nil || extHost != "127.0.0.1" {
			return fmt.Errorf("-ext-addr のホストは 127.0.0.1 を指定してください: %q", *extAddr)
		}
		extPort, err := strconv.Atoi(extPortStr)
		if err != nil || extPort < 1 || extPort > 65535 || extPort == 80 {
			return fmt.Errorf("-ext-addr のポートは 80 以外の 1〜65535 を指定してください: %q", *extAddr)
		}
	}

	configDir, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("設定フォルダを取得できませんでした: %w", err)
	}
	appDir := filepath.Join(configDir, "slide-remote")
	tokenPath := filepath.Join(appDir, "token")
	qrPath := filepath.Join(appDir, "qr.png")

	token, err := config.LoadOrCreateToken(tokenPath, *newToken)
	if err != nil {
		return fmt.Errorf("合言葉の読み込みに失敗しました: %w", err)
	}

	var extToken, extTokenPath string
	if useExt {
		extTokenPath = filepath.Join(appDir, "ext-token")
		extToken, err = config.LoadOrCreateToken(extTokenPath, *newToken)
		if err != nil {
			return fmt.Errorf("拡張用の合言葉の読み込みに失敗しました: %w", err)
		}
	}

	baseURL := strings.TrimRight(strings.TrimSpace(*baseURLFlag), "/")
	if baseURL == "" {
		detected, detectErr := detectTailscaleBaseURL()
		if detectErr != nil {
			return fmt.Errorf("Tailscale から URL を取得できませんでした。Tailscale を起動するか、-url を指定してください: %w", detectErr)
		}
		baseURL = detected
	}

	// ポートが使えないときに、使えない QR を出さないよう先に確保する。
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return fmt.Errorf("%s で待ち受けできません: %w", *addr, err)
	}
	defer listener.Close()

	var extListener net.Listener
	if useExt {
		extListener, err = net.Listen("tcp", *extAddr)
		if err != nil {
			return fmt.Errorf("拡張用アドレス %s で待ち受けできません: %w", *extAddr, err)
		}
		defer extListener.Close()
	}

	pairingURL := config.PairingURL(baseURL, token)
	qr, err := qrcode.New(pairingURL, qrcode.Medium)
	if err != nil {
		return fmt.Errorf("QR コードの生成に失敗しました: %w", err)
	}

	fmt.Println(qr.ToSmallString(false))
	fmt.Printf("URL: %s\n", pairingURL)
	fmt.Printf("待ち受け: http://%s\n", *addr)
	if useExt {
		fmt.Printf("拡張待ち受け: ws://%s/ext\n", *extAddr)
		fmt.Printf("拡張用の合言葉ファイル: %s\n", extTokenPath)
		escapedExtTokenPath := strings.ReplaceAll(extTokenPath, "'", "''")
		fmt.Printf("コピー用コマンド (PowerShell): Get-Content -Raw '%s' | Set-Clipboard\n", escapedExtTokenPath)
	}

	_, port, _ := net.SplitHostPort(*addr)
	if isTailscaleHost(baseURL) && port != "" {
		fmt.Printf("Tailscale 経由で接続するには `tailscale serve --bg %s` を実行してください。\n", port)
	}

	if *qrImage {
		if err := writeAndOpenQRImage(qr, appDir, qrPath); err != nil {
			fmt.Fprintf(os.Stderr, "QR 画像の書き出し/表示に失敗しました: %v\n", err)
		} else {
			fmt.Printf("QR 画像を保存しました: %s\n", qrPath)
		}
	}

	allowedOrigins := buildAllowedOrigins(baseURL, *addr)
	var src source.Source
	var gslidesSrc *gslides.Source
	switch *sourceFlag {
	case "auto":
		pptSrc := powerpoint.New(powerpoint.NewCOMBackend(), powerpoint.Options{})
		defer pptSrc.Close()
		gslidesSrc = gslides.New(gslides.Options{})
		defer gslidesSrc.Close()
		multiSrc := multi.New(pptSrc, gslidesSrc)
		defer multiSrc.Close()
		src = multiSrc
	case "powerpoint":
		pptSrc := powerpoint.New(powerpoint.NewCOMBackend(), powerpoint.Options{})
		defer pptSrc.Close()
		src = pptSrc
	case "gslides":
		gslidesSrc = gslides.New(gslides.Options{})
		defer gslidesSrc.Close()
		src = gslidesSrc
	case "fake":
		src = source.NewFake()
	}
	handler := server.New(server.Config{
		Token:          token,
		AllowedOrigins: allowedOrigins,
		Source:         src,
	})

	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	var extSrv *http.Server
	if useExt {
		extHandler := server.NewExt(server.ExtConfig{
			Token:  extToken,
			Host:   extListener.Addr().String(),
			Origin: extAllowedOrigin,
			Source: gslidesSrc,
		})
		extSrv = &http.Server{
			Addr:              *extAddr,
			Handler:           extHandler,
			ReadHeaderTimeout: 5 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 2)
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("HTTP サーバーの起動に失敗しました: %w", err)
		}
	}()

	if extSrv != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := extSrv.Serve(extListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("拡張用 HTTP サーバーの起動に失敗しました: %w", err)
			}
		}()
	}

	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-errCh:
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	if extSrv != nil {
		_ = extSrv.Shutdown(shutdownCtx)
	}

	wg.Wait()
	return serveErr
}

func detectTailscaleBaseURL() (string, error) {
	tsPath, err := exec.LookPath("tailscale")
	if err != nil {
		if _, statErr := os.Stat(windowsTailscalePath); statErr == nil {
			tsPath = windowsTailscalePath
		} else {
			return "", fmt.Errorf("tailscale コマンドが見つかりません: %w", err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), tailscaleTimeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, tsPath, "status", "--json").Output()
	if err != nil {
		return "", fmt.Errorf("tailscale status --json の実行に失敗しました: %w", err)
	}
	return config.BaseURLFromStatus(out)
}

func buildAllowedOrigins(baseURL, addr string) []string {
	seen := make(map[string]struct{})
	var origins []string
	add := func(origin string) {
		if origin == "" {
			return
		}
		if _, ok := seen[origin]; ok {
			return
		}
		seen[origin] = struct{}{}
		origins = append(origins, origin)
	}

	add(config.Origin(baseURL))
	if _, port, err := net.SplitHostPort(addr); err == nil && port != "" {
		add(config.Origin("http://127.0.0.1:" + port))
		add(config.Origin("http://localhost:" + port))
	}
	return origins
}

func isTailscaleHost(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	return strings.HasSuffix(strings.ToLower(u.Hostname()), ".ts.net")
}

func writeAndOpenQRImage(qr *qrcode.QRCode, appDir, qrPath string) error {
	pngBytes, err := qr.PNG(512)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(appDir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(qrPath, pngBytes, 0o600); err != nil {
		return err
	}
	return openWithDefaultViewer(qrPath)
}

func openWithDefaultViewer(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}
