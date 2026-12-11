// Package source 定義筆記的來源種類（影片、本機影音、網頁、PDF），並判斷輸入屬於哪一種。
package source

// Kind 是來源種類，也會寫進筆記屬性的 type。
type Kind string

const (
	Video Kind = "video" // 線上影片（YouTube、Facebook），透過 yt-dlp
	Media Kind = "media" // 本機影音檔
	Web   Kind = "web"   // 網頁文章
	PDF   Kind = "pdf"   // PDF 文件
)

// Spoken 表示文字來自語音（字幕或 Whisper），可能有同音錯字。
func (k Kind) Spoken() bool { return k == Video || k == Media || k == "" }

// Detect 判斷輸入是哪一種來源。目前只支援線上影片，其他來源之後加入。
func Detect(input string) Kind {
	return Video
}
