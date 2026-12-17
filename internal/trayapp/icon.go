package trayapp

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
)

const iconSize = 32

// IconICO は 32x32 の PNG を埋め込んだ ICO 形式のバイト列を返す。
func IconICO() []byte {
	img := drawTrayIcon()

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		// メモリ上の固定サイズ RGBA 画像の PNG エンコードは失敗しない。
		panic(err)
	}
	pngBytes := pngBuf.Bytes()

	const (
		iconDirSize      = 6
		iconDirEntrySize = 16
		imageOffset      = iconDirSize + iconDirEntrySize
	)

	out := make([]byte, imageOffset+len(pngBytes))
	// ICONDIR
	binary.LittleEndian.PutUint16(out[0:2], 0) // Reserved
	binary.LittleEndian.PutUint16(out[2:4], 1) // Type: 1 = ICO
	binary.LittleEndian.PutUint16(out[4:6], 1) // Count: 1 image

	// ICONDIRENTRY
	out[6] = iconSize                             // Width (32)
	out[7] = iconSize                             // Height (32)
	out[8] = 0                                    // ColorCount
	out[9] = 0                                    // Reserved
	binary.LittleEndian.PutUint16(out[10:12], 1)  // Planes
	binary.LittleEndian.PutUint16(out[12:14], 32) // BitCount
	binary.LittleEndian.PutUint32(out[14:18], uint32(len(pngBytes)))
	binary.LittleEndian.PutUint32(out[18:22], imageOffset) // ImageOffset

	copy(out[imageOffset:], pngBytes)
	return out
}

func drawTrayIcon() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, iconSize, iconSize))

	bg := color.RGBA{R: 0x1D, G: 0x6F, B: 0xE8, A: 0xFF}
	border := color.RGBA{R: 0x12, G: 0x4E, B: 0xA8, A: 0xFF}
	fg := color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}

	// 角丸の背景（32x32、半径 6）
	const (
		margin = 2
		radius = 6
	)
	for y := margin; y < iconSize-margin; y++ {
		for x := margin; x < iconSize-margin; x++ {
			if !inRoundedRect(x, y, margin, margin, iconSize-margin-1, iconSize-margin-1, radius) {
				continue
			}
			if !inRoundedRect(x, y, margin+1, margin+1, iconSize-margin-2, iconSize-margin-2, radius-1) {
				img.SetRGBA(x, y, border)
			} else {
				img.SetRGBA(x, y, bg)
			}
		}
	}

	// 中央に白い「次へ（再生）」三角形を描く
	for y := 9; y <= 22; y++ {
		dy := y - 15
		if dy < 0 {
			dy = -dy
		}
		if y >= 16 {
			dy = y - 16
		}
		maxX := 22 - dy*11/7
		for x := 12; x <= maxX; x++ {
			img.SetRGBA(x, y, fg)
		}
	}

	return img
}

func inRoundedRect(x, y, minX, minY, maxX, maxY, r int) bool {
	if x < minX || x > maxX || y < minY || y > maxY {
		return false
	}
	var cx, cy int
	switch {
	case x < minX+r && y < minY+r:
		cx, cy = minX+r, minY+r
	case x > maxX-r && y < minY+r:
		cx, cy = maxX-r, minY+r
	case x < minX+r && y > maxY-r:
		cx, cy = minX+r, maxY-r
	case x > maxX-r && y > maxY-r:
		cx, cy = maxX-r, maxY-r
	default:
		return true
	}
	dx := x - cx
	dy := y - cy
	return dx*dx+dy*dy <= r*r
}
