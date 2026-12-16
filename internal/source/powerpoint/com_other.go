//go:build !windows

package powerpoint

import (
	"errors"

	"github.com/KurenNagata/slide-remote/internal/source"
)

var errWindowsOnly = errors.New("PowerPoint 連携は Windows のみ対応しています")

type unsupportedBackend struct{}

// NewCOMBackend は Windows 以外では Init がエラーを返す Backend を返す。
func NewCOMBackend() Backend {
	return &unsupportedBackend{}
}

func (b *unsupportedBackend) Init() error {
	return errWindowsOnly
}

func (b *unsupportedBackend) Close() {}

func (b *unsupportedBackend) Snapshot() (source.State, error) {
	return source.State{App: defaultAppName}, errWindowsOnly
}

func (b *unsupportedBackend) Next() error {
	return errWindowsOnly
}

func (b *unsupportedBackend) Prev() error {
	return errWindowsOnly
}
