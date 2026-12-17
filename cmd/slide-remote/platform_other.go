//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

const defaultTrayMode = false

func hideCommandWindow(cmd *exec.Cmd) {}

func ensureConsole() {}

func reportMainError(err error) {
	fmt.Fprintf(os.Stderr, "エラー: %v\n", err)
}

func openWithDefaultViewer(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}

func signalTrayQuit() error {
	return nil
}

func runTray(opts appOptions) error {
	return errors.New("-tray は Windows でのみ利用できます")
}
