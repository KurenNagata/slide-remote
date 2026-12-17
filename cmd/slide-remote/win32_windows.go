package main

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	trayMutexName     = `Local\slide-remote`
	trayQuitEventName = `Local\slide-remote-quit`

	mbOK              = 0x00000000
	mbIconError       = 0x00000010
	mbIconInformation = 0x00000040
	mbSetForeground   = 0x00010000
)

var (
	errAlreadyRunning = errors.New("すでに起動しています")

	user32DLL       = windows.NewLazySystemDLL("user32.dll")
	procMessageBoxW = user32DLL.NewProc("MessageBoxW")
)

func acquireSingleInstanceMutex() (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(trayMutexName)
	if err != nil {
		return 0, fmt.Errorf("mutex 名の変換に失敗しました: %w", err)
	}
	h, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return 0, errAlreadyRunning
	}
	if err != nil {
		return 0, fmt.Errorf("mutex の作成に失敗しました: %w", err)
	}
	return h, nil
}

func createQuitEvent() (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(trayQuitEventName)
	if err != nil {
		return 0, fmt.Errorf("イベント名の変換に失敗しました: %w", err)
	}
	h, err := windows.CreateEvent(nil, 1, 0, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		_ = windows.ResetEvent(h)
		return h, nil
	}
	if err != nil {
		return 0, fmt.Errorf("終了イベントの作成に失敗しました: %w", err)
	}
	return h, nil
}

func signalTrayQuit() error {
	name, err := windows.UTF16PtrFromString(trayQuitEventName)
	if err != nil {
		return fmt.Errorf("イベント名の変換に失敗しました: %w", err)
	}
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return nil
		}
		return fmt.Errorf("終了イベントを開けませんでした: %w", err)
	}
	defer windows.CloseHandle(h)

	if err := windows.SetEvent(h); err != nil {
		return fmt.Errorf("終了通知の送信に失敗しました: %w", err)
	}
	return nil
}

func showMessageBox(title, text string, flags uint32) {
	titlePtr, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	textPtr, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	_, _, _ = procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(textPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(flags),
	)
}
