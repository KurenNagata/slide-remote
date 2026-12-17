package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	defaultTrayMode = true
	createNoWindow  = 0x08000000
)

var (
	procGetConsoleWindow = kernel32DLL.NewProc("GetConsoleWindow")
	procAllocConsole     = kernel32DLL.NewProc("AllocConsole")
)

type shownError struct {
	err error
}

func (e *shownError) Error() string {
	return e.err.Error()
}

func (e *shownError) Unwrap() error {
	return e.err
}

func wrapShownError(err error) error {
	if err == nil {
		return nil
	}
	return &shownError{err: err}
}

func hideCommandWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

func hasValidStdHandle(stdHandle uint32) bool {
	h, err := windows.GetStdHandle(stdHandle)
	if err != nil || h == 0 || h == windows.InvalidHandle {
		return false
	}
	ft, err := windows.GetFileType(h)
	if ft == windows.FILE_TYPE_UNKNOWN && err != nil {
		return false
	}
	return ft != windows.FILE_TYPE_UNKNOWN
}

// 自分で作ったコンソールは終了と同時に閉じるため、エラーは別途ダイアログで出す。
var allocatedConsole bool

func ensureConsole() {
	hwnd, _, _ := procGetConsoleWindow.Call()
	if hwnd != 0 || hasValidStdHandle(windows.STD_OUTPUT_HANDLE) {
		return
	}
	r, _, _ := procAllocConsole.Call()
	if r == 0 {
		return
	}
	allocatedConsole = true
	f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0)
	if err != nil {
		return
	}
	os.Stdout = f
	os.Stderr = f
}

func reportMainError(err error) {
	fmt.Fprintf(os.Stderr, "エラー: %v\n", err)
	var shown *shownError
	if errors.As(err, &shown) {
		return
	}
	if allocatedConsole || !hasValidStdHandle(windows.STD_ERROR_HANDLE) {
		showMessageBox(trayAppTitle, fmt.Sprintf("エラー:\n%v", err), mbOK|mbIconError|mbSetForeground)
	}
}

func openWithDefaultViewer(path string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}
