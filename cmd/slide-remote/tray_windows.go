package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"fyne.io/systray"
	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/sys/windows"

	"github.com/KurenNagata/slide-remote/internal/config"
	"github.com/KurenNagata/slide-remote/internal/server"
	"github.com/KurenNagata/slide-remote/internal/trayapp"
)

const (
	trayAppTitle  = "slide-remote"
	maxLogBytes   = 1 << 20 // 1MB
	qrDeleteAfter = 2 * time.Minute
)

type rotatingLogWriter struct {
	mu   sync.Mutex
	f    *os.File
	size int64
}

func newRotatingLogWriter(path string) (*rotatingLogWriter, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// O_APPEND で開くと Windows では Truncate できないため、末尾へ移動して追記する。
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &rotatingLogWriter{f: f, size: size}, nil
}

func (w *rotatingLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.size+int64(len(p)) > maxLogBytes {
		if err := w.f.Truncate(0); err == nil {
			if _, err := w.f.Seek(0, io.SeekStart); err == nil {
				w.size = 0
			}
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *rotatingLogWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

func runTray(opts appOptions) error {
	mutexHandle, err := acquireSingleInstanceMutex()
	if errors.Is(err, errAlreadyRunning) {
		showMessageBox(trayAppTitle, "すでに起動しています", mbOK|mbIconInformation|mbSetForeground)
		return nil
	}
	if err != nil {
		showMessageBox(trayAppTitle, fmt.Sprintf("起動に失敗しました:\n%v", err), mbOK|mbIconError|mbSetForeground)
		return wrapShownError(err)
	}

	quitEvent, err := createQuitEvent()
	if err != nil {
		_ = windows.CloseHandle(mutexHandle)
		showMessageBox(trayAppTitle, fmt.Sprintf("起動に失敗しました:\n%v", err), mbOK|mbIconError|mbSetForeground)
		return wrapShownError(err)
	}

	logPath := filepath.Join(opts.appDir, "slide-remote.log")
	logWriter, err := newRotatingLogWriter(logPath)
	if err != nil {
		_ = windows.CloseHandle(quitEvent)
		_ = windows.CloseHandle(mutexHandle)
		msg := fmt.Sprintf("ログファイルを開けませんでした:\n%v", err)
		showMessageBox(trayAppTitle, msg, mbOK|mbIconError|mbSetForeground)
		return wrapShownError(err)
	}
	logger := log.New(logWriter, "", log.LstdFlags)

	var (
		listener    net.Listener
		extListener net.Listener
	)
	failStartup := func(err error) error {
		logger.Printf("起動に失敗しました: %v", err)
		if extListener != nil {
			_ = extListener.Close()
		}
		if listener != nil {
			_ = listener.Close()
		}
		_ = logWriter.Close()
		_ = windows.CloseHandle(quitEvent)
		_ = windows.CloseHandle(mutexHandle)
		showMessageBox(trayAppTitle, fmt.Sprintf("起動に失敗しました:\n%v", err), mbOK|mbIconError|mbSetForeground)
		return wrapShownError(err)
	}

	// 起動時に残っている QR 画像を消しておく。
	_ = os.Remove(opts.qrPath)

	token, err := config.LoadOrCreateToken(opts.tokenPath, opts.newToken)
	if err != nil {
		return failStartup(fmt.Errorf("合言葉の読み込みに失敗しました: %w", err))
	}

	var extToken string
	if opts.useExt {
		extToken, err = config.LoadOrCreateToken(opts.extTokenPath, opts.newToken)
		if err != nil {
			return failStartup(fmt.Errorf("拡張用の合言葉の読み込みに失敗しました: %w", err))
		}
	}

	listener, err = net.Listen("tcp", opts.addr)
	if err != nil {
		return failStartup(fmt.Errorf("%s で待ち受けできません: %w", opts.addr, err))
	}
	if opts.useExt {
		extListener, err = net.Listen("tcp", opts.extAddr)
		if err != nil {
			return failStartup(fmt.Errorf("拡張用アドレス %s で待ち受けできません: %w", opts.extAddr, err))
		}
	}

	src, gslidesSrc, closeSource := openSource(opts.sourceFlag)
	exePath, _ := os.Executable()

	ctx, cancel := context.WithCancel(context.Background())

	var (
		mu           sync.Mutex
		baseURL      string
		srv          *http.Server
		extSrv       *http.Server
		qrTimer      *time.Timer
		wg           sync.WaitGroup
		shutdownOnce sync.Once
	)

	onReady := func() {
		systray.SetIcon(trayapp.IconICO())
		systray.SetTooltip(trayAppTitle)

		statusItem := systray.AddMenuItem("起動しています...", "")
		statusItem.Disable()

		systray.AddSeparator()

		qrItem := systray.AddMenuItem("QR を表示", "スマホ接続用の QR コードを表示")
		qrItem.Disable()

		var copyExtItem *systray.MenuItem
		var copyExtCh <-chan struct{}
		if opts.useExt {
			copyExtItem = systray.AddMenuItem("拡張の合言葉をコピー", "Chrome 拡張用の合言葉をクリップボードにコピー")
			copyExtCh = copyExtItem.ClickedCh
		}

		autoStartAllowed := isUnderInstallDir(exePath)
		autoStartChecked := autoStartAllowed && isAutoStartEnabled(exePath)
		autoStartItem := systray.AddMenuItemCheckbox("ログイン時に自動起動する", "Windows ログイン時に自動で起動する", autoStartChecked)
		if !autoStartAllowed {
			autoStartItem.Disable()
		}

		logItem := systray.AddMenuItem("ログを開く", "ログファイルを開く")

		systray.AddSeparator()

		quitItem := systray.AddMenuItem("終了", "slide-remote を終了")

		var (
			statusMu      sync.Mutex
			serverStopped bool
		)
		setStatus := func(text string) {
			statusMu.Lock()
			defer statusMu.Unlock()
			if serverStopped {
				return
			}
			statusItem.SetTitle(text)
			systray.SetTooltip(text)
		}
		markServerStopped := func() {
			statusMu.Lock()
			defer statusMu.Unlock()
			serverStopped = true
			statusItem.SetTitle("サーバーが停止しました")
			systray.SetTooltip("サーバーが停止しました")
		}

		// 拡張用サーバーは Tailscale の URL を待たずに起動直後から待ち受ける。
		if opts.useExt {
			extHandler := server.NewExt(server.ExtConfig{
				Token:  extToken,
				Host:   extListener.Addr().String(),
				Origin: extAllowedOrigin,
				Source: gslidesSrc,
			})
			es := &http.Server{
				Addr:              opts.extAddr,
				Handler:           extHandler,
				ReadHeaderTimeout: 5 * time.Second,
				IdleTimeout:       60 * time.Second,
				ErrorLog:          logger,
			}

			mu.Lock()
			extSrv = es
			mu.Unlock()

			logger.Printf("拡張用サーバーを起動しました (待ち受け: %s)", opts.extAddr)

			wg.Add(1)
			go func() {
				defer wg.Done()
				if serveErr := es.Serve(extListener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
					if ctx.Err() == nil {
						logger.Printf("拡張用 HTTP サーバーが停止しました: %v", serveErr)
						markServerStopped()
						go showMessageBox(trayAppTitle, fmt.Sprintf("拡張用 HTTP サーバーが停止しました:\n%v", serveErr), mbOK|mbIconError|mbSetForeground)
					}
				}
			}()
		}

		// URL を取得してからサーバーを起動し、スライド状態を購読する。
		wg.Add(1)
		go func() {
			defer wg.Done()

			resolvedURL := opts.baseURL
			if resolvedURL == "" {
				setStatus("Tailscale を待っています")
				logger.Println("Tailscale の URL を待機しています")

				var lastErr string
				detectFn := func() (string, error) {
					u, detectErr := detectTailscaleBaseURL(ctx)
					if detectErr != nil && ctx.Err() == nil {
						if msg := detectErr.Error(); msg != lastErr {
							lastErr = msg
							logger.Printf("Tailscale の確認に失敗しました: %v", detectErr)
						}
					}
					return u, detectErr
				}
				waitFn := func(wctx context.Context, d time.Duration) error {
					t := time.NewTimer(d)
					defer t.Stop()
					select {
					case <-wctx.Done():
						return wctx.Err()
					case <-t.C:
						return nil
					}
				}

				u, waitErr := trayapp.WaitForBaseURL(ctx, detectFn, waitFn)
				if waitErr != nil {
					return
				}
				resolvedURL = u
			}

			allowedOrigins := buildAllowedOrigins(resolvedURL, opts.addr)
			handler := server.New(server.Config{
				Token:          token,
				AllowedOrigins: allowedOrigins,
				Source:         src,
			})
			s := &http.Server{
				Addr:              opts.addr,
				Handler:           handler,
				ReadHeaderTimeout: 5 * time.Second,
				ErrorLog:          logger,
			}

			mu.Lock()
			if ctx.Err() != nil {
				mu.Unlock()
				return
			}
			baseURL = resolvedURL
			srv = s
			mu.Unlock()

			logger.Printf("サーバーを起動しました (待ち受け: %s)", opts.addr)
			if _, port, err := net.SplitHostPort(opts.addr); err == nil && port != "" && isTailscaleHost(resolvedURL) {
				// 設定に時間がかかってもサーバーの起動と UI を待たせないよう、別 goroutine で行う。
				wg.Add(1)
				go func() {
					defer wg.Done()
					serveErr := ensureTailscaleServe(ctx, port, runTailscale)
					if ctx.Err() != nil {
						return
					}
					if serveErr != nil {
						logger.Printf("Tailscale の中継設定に失敗しました。手動で tailscale serve --bg %s を実行してください: %v", port, serveErr)
					} else {
						logger.Printf("Tailscale の中継を設定しました (tailscale serve --bg %s)", port)
					}
				}()
			}

			wg.Add(1)
			go func() {
				defer wg.Done()
				if serveErr := s.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
					if ctx.Err() == nil {
						logger.Printf("HTTP サーバーが停止しました: %v", serveErr)
						markServerStopped()
						go showMessageBox(trayAppTitle, fmt.Sprintf("HTTP サーバーが停止しました:\n%v", serveErr), mbOK|mbIconError|mbSetForeground)
					}
				}
			}()

			qrItem.Enable()

			stateCh, unsub := src.Subscribe()
			defer unsub()
			setStatus(trayapp.StatusText(src.State()))

			for {
				select {
				case <-ctx.Done():
					return
				case st, ok := <-stateCh:
					if !ok {
						return
					}
					setStatus(trayapp.StatusText(st))
				}
			}
		}()

		// トレイメニューの操作を処理する。
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return

				case <-qrItem.ClickedCh:
					mu.Lock()
					u := baseURL
					mu.Unlock()
					if u == "" {
						continue
					}
					pairingURL := config.PairingURL(u, token)
					qr, qrErr := qrcode.New(pairingURL, qrcode.Medium)
					if qrErr != nil {
						logger.Printf("QR コードの生成に失敗しました: %v", qrErr)
						continue
					}
					mu.Lock()
					if qrTimer != nil {
						qrTimer.Stop()
						qrTimer = nil
					}
					mu.Unlock()

					if qrErr := writeAndOpenQRImage(qr, opts.appDir, opts.qrPath); qrErr != nil {
						_ = os.Remove(opts.qrPath)
						logger.Printf("QR 画像の書き出し/表示に失敗しました: %v", qrErr)
						continue
					}
					logger.Println("QR 画像を表示しました")

					mu.Lock()
					if ctx.Err() != nil {
						mu.Unlock()
						_ = os.Remove(opts.qrPath)
						continue
					}
					if qrTimer != nil {
						qrTimer.Stop()
					}
					qrTimer = time.AfterFunc(qrDeleteAfter, func() {
						_ = os.Remove(opts.qrPath)
					})
					mu.Unlock()

				case <-copyExtCh:
					if copyErr := copyTextToClipboard(extToken); copyErr != nil {
						logger.Printf("拡張の合言葉のコピーに失敗しました: %v", copyErr)
						go showMessageBox(trayAppTitle, fmt.Sprintf("クリップボードへのコピーに失敗しました:\n%v", copyErr), mbOK|mbIconError|mbSetForeground)
					} else {
						logger.Println("拡張の合言葉をクリップボードにコピーしました")
					}

				case <-autoStartItem.ClickedCh:
					if !autoStartAllowed {
						continue
					}
					next := !autoStartChecked
					if regErr := setAutoStart(exePath, next); regErr != nil {
						logger.Printf("自動起動の設定変更に失敗しました: %v", regErr)
						go showMessageBox(trayAppTitle, fmt.Sprintf("自動起動の設定変更に失敗しました:\n%v", regErr), mbOK|mbIconError|mbSetForeground)
						continue
					}
					autoStartChecked = next
					if next {
						autoStartItem.Check()
						logger.Println("ログイン時の自動起動を有効にしました")
					} else {
						autoStartItem.Uncheck()
						logger.Println("ログイン時の自動起動を無効にしました")
					}

				case <-logItem.ClickedCh:
					if openErr := openWithDefaultViewer(logPath); openErr != nil {
						logger.Printf("ログファイルを開けませんでした: %v", openErr)
					}

				case <-quitItem.ClickedCh:
					logger.Println("メニューから終了が選択されました")
					systray.Quit()
					return
				}
			}
		}()

		// -quit からの終了通知を待つ。
		wg.Add(1)
		go func() {
			defer wg.Done()
			event, waitErr := windows.WaitForSingleObject(quitEvent, windows.INFINITE)
			if waitErr == nil && event == windows.WAIT_OBJECT_0 && ctx.Err() == nil {
				logger.Println("終了要求を受け取りました")
				systray.Quit()
			}
		}()
	}

	onExit := func() {
		shutdownOnce.Do(func() {
			logger.Println("終了処理を開始します")
			cancel()
			_ = windows.SetEvent(quitEvent)

			mu.Lock()
			if qrTimer != nil {
				qrTimer.Stop()
				qrTimer = nil
			}
			s, es := srv, extSrv
			mu.Unlock()

			if s != nil || es != nil {
				shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer shutdownCancel()
				if s != nil {
					_ = s.Shutdown(shutdownCtx)
				}
				if es != nil {
					_ = es.Shutdown(shutdownCtx)
				}
			}
			_ = listener.Close()
			if extListener != nil {
				_ = extListener.Close()
			}

			closeSource()
			_ = os.Remove(opts.qrPath)

			wg.Wait()

			mu.Lock()
			if qrTimer != nil {
				qrTimer.Stop()
				qrTimer = nil
			}
			mu.Unlock()
			_ = os.Remove(opts.qrPath)

			_ = windows.CloseHandle(quitEvent)
			_ = windows.CloseHandle(mutexHandle)
			_ = logWriter.Close()
		})
	}

	systray.Run(onReady, onExit)
	return nil
}
