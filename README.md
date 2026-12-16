# slide-remote

iPhone から、Windows 11 の PC で発表中の PowerPoint / Google スライドを操作し、スピーカーノートを確認するアプリ。自分用。

## 機能

- 次へ・戻る
- スピーカーノート、スライドのタイトル、ページ番号の表示
- 経過時間タイマー（一時停止・再開・リセット）
- PowerPoint と Google スライドで同じ画面を使う

## 画面

案I（白背景、Apple の Liquid Glass 風）。
モック: https://claude.ai/artifact/QNDthb6rYpdjdZ2MtwiDz6 （非公開）

上から順に:

1. 接続状態とアプリ名（PowerPoint / Google スライド）
2. タイマー（大きく左側）とページ番号（右側）
3. 一時停止・再開 / リセット
4. 進行状況バー
5. スライドのタイトル
6. ノート（スクロール可）
7. 戻る（小）/ 次へ（大）

## 構成

```
iPhone のブラウザ
   |  Tailscale（HTTPS / WebSocket）
Go サーバー（PC の exe、QR コードを表示）
   |-- PowerPoint     : COM（go-ole）
   `-- Google スライド : 自作の Chrome 拡張
```

- PC 側に専用の GUI アプリは作らない
- PowerPoint の COM 呼び出しは、専用の 1 スレッドにまとめる（`runtime.LockOSThread`）
- Google スライドのノートは、発表者ビューの画面から読む
- Chrome 拡張からサーバーへの接続は、content script ではなく Service Worker から行う（Chrome のローカルネットワークアクセス制限のため）
- 2 つの発表元は、共通の形式（タイトル・ノート・ページ番号）と共通の命令（次へ・戻る）で扱う
- スライドショー中の方に自動で接続する。両方なら、後から始めた方
- タイマーは iPhone 側で動かす
- 画面の自動ロックは Screen Wake Lock で防ぐ（HTTPS が必要。`tailscale serve` を使う）
- QR コードに含めた合言葉（トークン）で接続を保護する

## 開発の段階

各段階で、フォーマット・静的解析・ビルド・テストを確認する。

| 段階 | 内容 | 完了の条件 |
|---|---|---|
| 1 | Google スライドのノートとページ番号を取得する試作 | 実際のスライドで取得できる |
| 2 | Go サーバー + 案I の画面（仮データ）+ QR 接続 | iPhone から操作できる。発表場所の回線で遅延を実測する |
| 3 | PowerPoint 対応 | 送り・戻りができ、ノートが一致する |
| 4 | Google スライド対応 | 送り・戻りができ、ノートが一致する |

不確実なのは Google スライドのため、最初に試す。

## 回線

- 通常は Tailscale を使う（PC と iPhone が別の Wi-Fi でもよい）
- `tailscale ping` で直接接続か中継接続かを確認する
- 遅い場合やネットがない場所の予備は、テザリング（USB または Bluetooth）

## 注意・未確認の点

- Google 側の画面変更で Chrome 拡張が動かなくなる可能性がある（代替は Slides API。Google の認証設定が必要）
- Google スライドのページ番号が正確に取れるかは未確認
- 通常の Tailscale 利用には、両方の端末のインターネット接続が必要
- テザリングでの接続（特にオフライン時）は未確認。実機で確認する
- 遅延は未測定
- 認証まわりのレビューは未実施
- Tailscale のアカウント作成とインストールは本人が行う
