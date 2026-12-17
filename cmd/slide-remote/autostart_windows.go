package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	autoStartRunKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	autoStartValueName  = "slide-remote"
)

func isUnderInstallDir(exePath string) bool {
	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localAppData == "" || strings.TrimSpace(exePath) == "" {
		return false
	}
	installExe := filepath.Clean(filepath.Join(localAppData, "Programs", "slide-remote", "slide-remote.exe"))
	cleanExe := filepath.Clean(exePath)
	return strings.EqualFold(cleanExe, installExe)
}

func autoStartCommand(exePath string) string {
	return `"` + filepath.Clean(exePath) + `"`
}

func isAutoStartEnabled(exePath string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, autoStartRunKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()

	val, _, err := k.GetStringValue(autoStartValueName)
	if err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(val), autoStartCommand(exePath))
}

func setAutoStart(exePath string, enable bool) error {
	if enable {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, autoStartRunKeyPath, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		return k.SetStringValue(autoStartValueName, autoStartCommand(exePath))
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, autoStartRunKeyPath, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()

	err = k.DeleteValue(autoStartValueName)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}
