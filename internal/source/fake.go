package source

import (
	"context"
	"sync"
)

type fakeSlide struct {
	title string
	note  string
}

var defaultFakeSlides = []fakeSlide{
	{
		title: "はじめに",
		note:  "本日はお集まりいただきありがとうございます。\n\nまずは全体の流れと、今日お伝えしたいポイントを 3 つに絞って紹介します。",
	},
	{
		title: "背景と課題",
		note:  "発表中に手元のスマホからスライド操作とノート確認を同時に行いたいという課題があります。\n\nノートが長い場合でも、この領域だけがスムーズにスクロールできることを確認します。\n\n・片手で次のスライドへ進めること\n・経過時間と現在ページが一目でわかること\n・回線の遅延をリアルタイムに確認できること\n\nここまでスクロールできれば、実際の発表でも余裕を持ってノートを読めます。",
	},
	{
		title: "構成と仕組み",
		note:  "PC 側の Go サーバーが画面を配信し、WebSocket でスライドの操作と状態を同期します。\n\nTailscale 経由の HTTPS 接続を使うことで、安全な通信と Screen Wake Lock の両方を実現します。",
	},
	{
		title: "まとめ",
		note:  "以上でデモは終了です。\n\n質疑応答に移ります。ご清聴ありがとうございました。",
	},
}

// Fake は仮データで動作する Source の実装。
type Fake struct {
	mu     sync.Mutex
	slides []fakeSlide
	index  int
	subs   map[int]chan State
	nextID int
}

var _ Source = (*Fake)(nil)

func NewFake() *Fake {
	slides := make([]fakeSlide, len(defaultFakeSlides))
	copy(slides, defaultFakeSlides)
	return &Fake{
		slides: slides,
		subs:   make(map[int]chan State),
	}
}

func (f *Fake) stateLocked() State {
	s := f.slides[f.index]
	return State{
		App:   "テスト",
		Title: s.title,
		Note:  s.note,
		Page:  f.index + 1,
		Total: len(f.slides),
	}
}

func (f *Fake) State() State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stateLocked()
}

func (f *Fake) Next(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.index >= len(f.slides)-1 {
		return nil
	}
	f.index++
	f.notifyLocked(f.stateLocked())
	return nil
}

func (f *Fake) Prev(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.index <= 0 {
		return nil
	}
	f.index--
	f.notifyLocked(f.stateLocked())
	return nil
}

func (f *Fake) Subscribe() (<-chan State, func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.nextID
	f.nextID++
	ch := make(chan State, 1)
	f.subs[id] = ch

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			f.mu.Lock()
			delete(f.subs, id)
			f.mu.Unlock()
		})
	}
}

func (f *Fake) notifyLocked(st State) {
	for _, ch := range f.subs {
		select {
		case <-ch:
		default:
		}
		ch <- st
	}
}
