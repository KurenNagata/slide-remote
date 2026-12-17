package trayapp

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"
)

func TestIconICO(t *testing.T) {
	ico := IconICO()
	const headerSize = 22
	if len(ico) <= headerSize {
		t.Fatalf("len(IconICO()) = %d, want > %d", len(ico), headerSize)
	}

	// ICONDIR
	if got := binary.LittleEndian.Uint16(ico[0:2]); got != 0 {
		t.Errorf("ICO reserved = %d, want 0", got)
	}
	if got := binary.LittleEndian.Uint16(ico[2:4]); got != 1 {
		t.Errorf("ICO type = %d, want 1", got)
	}
	if got := binary.LittleEndian.Uint16(ico[4:6]); got != 1 {
		t.Errorf("ICO count = %d, want 1", got)
	}

	// ICONDIRENTRY
	if got := ico[6]; got != 32 {
		t.Errorf("ICO width = %d, want 32", got)
	}
	if got := ico[7]; got != 32 {
		t.Errorf("ICO height = %d, want 32", got)
	}
	if got := binary.LittleEndian.Uint16(ico[10:12]); got != 1 {
		t.Errorf("ICO planes = %d, want 1", got)
	}
	if got := binary.LittleEndian.Uint16(ico[12:14]); got != 32 {
		t.Errorf("ICO bitCount = %d, want 32", got)
	}
	bytesInRes := binary.LittleEndian.Uint32(ico[14:18])
	imageOffset := binary.LittleEndian.Uint32(ico[18:22])
	if imageOffset != headerSize {
		t.Errorf("ICO imageOffset = %d, want %d", imageOffset, headerSize)
	}
	if int(bytesInRes) != len(ico)-headerSize {
		t.Errorf("ICO bytesInRes = %d, want %d", bytesInRes, len(ico)-headerSize)
	}

	// 埋め込み PNG の検証
	pngData := ico[imageOffset:]
	cfg, err := png.DecodeConfig(bytes.NewReader(pngData))
	if err != nil {
		t.Fatalf("png.DecodeConfig() error = %v", err)
	}
	if cfg.Width != 32 || cfg.Height != 32 {
		t.Errorf("PNG size = %dx%d, want 32x32", cfg.Width, cfg.Height)
	}
}
