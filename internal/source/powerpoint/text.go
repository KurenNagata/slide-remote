package powerpoint

import "strings"

// TextShape はスライド上のテキストを持つ図形を表す。
type TextShape struct {
	Text string
	Top  float64
	Left float64
}

// NormalizeText は CRLF、CR、垂直タブ(\v)を LF に変換し、前後の空白と改行を削除する。
func NormalizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\v", "\n")
	return strings.TrimSpace(s)
}

func firstLine(s string) string {
	n := NormalizeText(s)
	if n == "" {
		return ""
	}
	if i := strings.IndexByte(n, '\n'); i >= 0 {
		return strings.TrimSpace(n[:i])
	}
	return n
}

// PickTitle はプレースホルダーのタイトル、または最も上(同じなら左)の非空図形の1行目を返す。
func PickTitle(placeholderTitle string, shapes []TextShape) string {
	if line := firstLine(placeholderTitle); line != "" {
		return line
	}

	var best string
	var bestTop, bestLeft float64
	found := false

	for _, sh := range shapes {
		line := firstLine(sh.Text)
		if line == "" {
			continue
		}
		if !found || sh.Top < bestTop || (sh.Top == bestTop && sh.Left < bestLeft) {
			best = line
			bestTop = sh.Top
			bestLeft = sh.Left
			found = true
		}
	}
	return best
}
