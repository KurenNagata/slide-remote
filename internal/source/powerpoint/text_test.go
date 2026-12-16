package powerpoint

import "testing"

func TestNormalizeText(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "empty",
			in:   "",
			want: "",
		},
		{
			name: "whitespace_and_newlines_only",
			in:   " \t\r\n\v\r ",
			want: "",
		},
		{
			name: "plain_text",
			in:   "Hello PowerPoint",
			want: "Hello PowerPoint",
		},
		{
			name: "crlf_to_lf",
			in:   "line1\r\nline2\r\nline3",
			want: "line1\nline2\nline3",
		},
		{
			name: "cr_to_lf",
			in:   "line1\rline2\rline3",
			want: "line1\nline2\nline3",
		},
		{
			name: "vtab_to_lf",
			in:   "line1\vline2\vline3",
			want: "line1\nline2\nline3",
		},
		{
			name: "mixed_line_endings",
			in:   "a\r\nb\rc\vd\ne",
			want: "a\nb\nc\nd\ne",
		},
		{
			name: "trim_leading_and_trailing_spaces_and_newlines",
			in:   "  \t\r\nhello\r\nworld\v \t \r ",
			want: "hello\nworld",
		},
		{
			name: "preserve_blank_lines_inside",
			in:   "a\r\n\r\nb\r\rc",
			want: "a\n\nb\n\nc",
		},
		{
			name: "japanese_text",
			in:   "  スライド1\r\n箇条書き1\v補足  \r",
			want: "スライド1\n箇条書き1\n補足",
		},
		{
			name: "preserve_inner_spaces",
			in:   "  a  b \n c  ",
			want: "a  b \n c",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := NormalizeText(tc.in)
			if got != tc.want {
				t.Errorf("NormalizeText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestPickTitle(t *testing.T) {
	tests := []struct {
		name             string
		placeholderTitle string
		shapes           []TextShape
		want             string
	}{
		{
			name:             "placeholder_takes_precedence",
			placeholderTitle: "Main Title",
			shapes: []TextShape{
				{Text: "Shape Title", Top: 0, Left: 0},
			},
			want: "Main Title",
		},
		{
			name:             "placeholder_first_line_after_normalize_crlf",
			placeholderTitle: "\r\n  タイトル\r\nサブタイトル",
			shapes: []TextShape{
				{Text: "Other", Top: 1, Left: 1},
			},
			want: "タイトル",
		},
		{
			name:             "placeholder_first_line_after_normalize_vtab",
			placeholderTitle: "見出し\v2行目",
			shapes:           nil,
			want:             "見出し",
		},
		{
			name:             "placeholder_whitespace_only_falls_back_to_shapes",
			placeholderTitle: " \t\r\n\v ",
			shapes: []TextShape{
				{Text: "Bottom", Top: 200, Left: 10},
				{Text: "Topmost", Top: 10, Left: 50},
				{Text: "Middle", Top: 100, Left: 20},
			},
			want: "Topmost",
		},
		{
			name:             "same_top_picks_smallest_left",
			placeholderTitle: "",
			shapes: []TextShape{
				{Text: "Right", Top: 50, Left: 300},
				{Text: "Leftmost", Top: 50, Left: 20},
				{Text: "Center", Top: 50, Left: 120},
			},
			want: "Leftmost",
		},
		{
			name:             "shape_first_line_after_normalize",
			placeholderTitle: "",
			shapes: []TextShape{
				{Text: "\r\n  図形タイトル\r2行目\v3行目", Top: 10, Left: 10},
			},
			want: "図形タイトル",
		},
		{
			name:             "skip_empty_shapes_with_smaller_top",
			placeholderTitle: "",
			shapes: []TextShape{
				{Text: "", Top: 0, Left: 0},
				{Text: " \r\n\v\t ", Top: 5, Left: 5},
				{Text: "Valid Shape", Top: 30, Left: 40},
				{Text: "Lower Shape", Top: 60, Left: 10},
			},
			want: "Valid Shape",
		},
		{
			name:             "no_placeholder_and_no_shapes",
			placeholderTitle: "",
			shapes:           nil,
			want:             "",
		},
		{
			name:             "all_shapes_empty_after_normalize",
			placeholderTitle: "   ",
			shapes: []TextShape{
				{Text: "", Top: 1, Left: 1},
				{Text: "\r\n\v", Top: 2, Left: 2},
			},
			want: "",
		},
		{
			name:             "negative_coordinates",
			placeholderTitle: "",
			shapes: []TextShape{
				{Text: "Zero", Top: 0, Left: 0},
				{Text: "NegativeTop", Top: -10.5, Left: 100},
				{Text: "NegativeTopAndLeft", Top: -10.5, Left: -5.0},
			},
			want: "NegativeTopAndLeft",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := PickTitle(tc.placeholderTitle, tc.shapes)
			if got != tc.want {
				t.Errorf("PickTitle(%q, %+v) = %q, want %q", tc.placeholderTitle, tc.shapes, got, tc.want)
			}
		})
	}
}
