package main

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
	hwndMessage   = ^uintptr(2) // (HWND)-3

	clipboardOpenRetries    = 10
	clipboardOpenRetryDelay = 30 * time.Millisecond
)

var (
	kernel32DLL = windows.NewLazySystemDLL("kernel32.dll")

	procCreateWindowExW          = user32DLL.NewProc("CreateWindowExW")
	procDestroyWindow            = user32DLL.NewProc("DestroyWindow")
	procOpenClipboard            = user32DLL.NewProc("OpenClipboard")
	procCloseClipboard           = user32DLL.NewProc("CloseClipboard")
	procEmptyClipboard           = user32DLL.NewProc("EmptyClipboard")
	procSetClipboardData         = user32DLL.NewProc("SetClipboardData")
	procRegisterClipboardFormatW = user32DLL.NewProc("RegisterClipboardFormatW")

	procGlobalAlloc   = kernel32DLL.NewProc("GlobalAlloc")
	procGlobalLock    = kernel32DLL.NewProc("GlobalLock")
	procGlobalUnlock  = kernel32DLL.NewProc("GlobalUnlock")
	procGlobalFree    = kernel32DLL.NewProc("GlobalFree")
	procRtlMoveMemory = kernel32DLL.NewProc("RtlMoveMemory")
)

var clipboardExclusionFormats = []string{
	"ExcludeClipboardContentFromMonitorProcessing",
	"CanIncludeInClipboardHistory",
	"CanUploadClipboardDataToCloud",
}

func copyTextToClipboard(text string) error {
	errCh := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		errCh <- copyTextToClipboardLocked(text)
	}()
	return <-errCh
}

func copyTextToClipboardLocked(text string) error {
	utf16, err := windows.UTF16FromString(text)
	if err != nil {
		return fmt.Errorf("UTF-16 変換に失敗しました: %w", err)
	}
	textBytes := make([]byte, len(utf16)*2)
	for i, v := range utf16 {
		binary.LittleEndian.PutUint16(textBytes[i*2:], v)
	}

	exclusionFormatIDs := make([]uint32, len(clipboardExclusionFormats))
	for i, name := range clipboardExclusionFormats {
		fmtID, err := registerClipboardFormat(name)
		if err != nil {
			return fmt.Errorf("クリップボード形式 %s の登録に失敗しました: %w", name, err)
		}
		exclusionFormatIDs[i] = fmtID
	}

	className, err := windows.UTF16PtrFromString("STATIC")
	if err != nil {
		return fmt.Errorf("ウィンドウクラス名の変換に失敗しました: %w", err)
	}
	hwnd, _, createErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		0,
		0,
		0, 0, 0, 0,
		hwndMessage,
		0, 0, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("メッセージ専用ウィンドウの作成に失敗しました: %w", createErr)
	}
	defer procDestroyWindow.Call(hwnd)

	var openErr error
	opened := false
	for i := 0; i < clipboardOpenRetries; i++ {
		r, _, err := procOpenClipboard.Call(hwnd)
		if r != 0 {
			opened = true
			break
		}
		openErr = err
		time.Sleep(clipboardOpenRetryDelay)
	}
	if !opened {
		return fmt.Errorf("クリップボードを開けませんでした: %w", openErr)
	}
	defer procCloseClipboard.Call()

	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("クリップボードの初期化に失敗しました: %w", err)
	}

	// 除外指定を先に置き、途中で失敗しても合言葉が履歴に残らないようにする。
	dwordZero := []byte{0, 0, 0, 0}
	for i, fmtID := range exclusionFormatIDs {
		if err := setClipboardBytes(fmtID, dwordZero); err != nil {
			return fmt.Errorf("クリップボード形式 %s の設定に失敗しました: %w", clipboardExclusionFormats[i], err)
		}
	}
	if err := setClipboardBytes(cfUnicodeText, textBytes); err != nil {
		return fmt.Errorf("クリップボードへのテキスト設定に失敗しました: %w", err)
	}

	return nil
}

func registerClipboardFormat(name string) (uint32, error) {
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	r, _, callErr := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(namePtr)))
	if r == 0 {
		return 0, callErr
	}
	return uint32(r), nil
}

func setClipboardBytes(format uint32, data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("クリップボードに設定するデータが空です")
	}
	hMem, _, allocErr := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if hMem == 0 {
		return fmt.Errorf("GlobalAlloc: %w", allocErr)
	}
	ptr, _, lockErr := procGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("GlobalLock: %w", lockErr)
	}
	_, _, _ = procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	_, _, _ = procGlobalUnlock.Call(hMem)

	r, _, setErr := procSetClipboardData.Call(uintptr(format), hMem)
	if r == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("SetClipboardData: %w", setErr)
	}
	// SetClipboardData 成功後は OS がメモリを所有するため GlobalFree しない。
	return nil
}
