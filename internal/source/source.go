package source

import "context"

// State は発表中のスライドの現在の状態を表す。
type State struct {
	App   string `json:"app"`
	Title string `json:"title"`
	Note  string `json:"note"`
	Page  int    `json:"page"`
	Total int    `json:"total"`
}

// Source はスライドの操作と状態取得を行う共通インターフェース。
type Source interface {
	State() State
	Next(ctx context.Context) error
	Prev(ctx context.Context) error
	Subscribe() (<-chan State, func())
}
