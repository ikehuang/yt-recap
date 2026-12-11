// Package source 定義筆記的來源種類（影片、本機影音、網頁、PDF），並判斷輸入屬於哪一種。
package source

import (
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

// Kind 是來源種類，也會寫進筆記屬性的 type。
type Kind string

const (
	Video Kind = "video" // 線上影片（YouTube、Facebook），透過 yt-dlp
	Media Kind = "media" // 本機影音檔
	Web   Kind = "web"   // 網頁文章
	PDF   Kind = "pdf"   // PDF 文件

	// Unsupported 是本機檔案但不是支援的類型。
	Unsupported Kind = "unsupported"
)

// Spoken 表示文字來自語音（字幕或 Whisper），可能有同音錯字。
func (k Kind) Spoken() bool { return k == Video || k == Media || k == "" }

// MediaExts 是支援的本機影音副檔名（小寫、含點）。
var MediaExts = []string{
	".mp3", ".m4a", ".wav", ".aac", ".flac", ".ogg", ".opus", ".wma",
	".mp4", ".mov", ".m4v", ".mkv", ".webm", ".avi",
}

// FileExts 是所有支援的本機檔案副檔名（影音 + PDF），選檔視窗與錯誤訊息用。
func FileExts() []string { return append(append([]string{}, MediaExts...), ".pdf") }

// winDrive 是 Windows 磁碟路徑開頭，例如 C:\ 或 C:/。
var winDrive = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// Clean 整理使用者輸入：去掉前後空白與引號（Windows「複製路徑」會帶雙引號），file:// 網址轉成路徑。
func Clean(input string) string {
	s := strings.TrimSpace(input)
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			p := u.Path
			if winDrive.MatchString(strings.TrimPrefix(p, "/")) { // file:///C:/x → C:/x
				p = strings.TrimPrefix(p, "/")
			}
			return filepath.FromSlash(p)
		}
	}
	return s
}

// IsLocalPath 判斷輸入看起來是不是本機路徑（不檢查檔案是否存在）。
func IsLocalPath(s string) bool {
	return strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~") || strings.HasPrefix(s, `\\`) || winDrive.MatchString(s)
}

// videoHosts 是一律交給 yt-dlp 的影片網站（含子網域，例如 m.youtube.com）。
var videoHosts = []string{
	"youtube.com", "youtu.be", "youtube-nocookie.com",
	"facebook.com", "fb.watch", "fb.com",
	"vimeo.com", "bilibili.com", "b23.tv",
}

// IsVideoHost 判斷網址是不是已知的影片網站。
func IsVideoHost(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range videoHosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// Detect 判斷輸入是哪一種來源。輸入要先經過 Clean。
//   - 本機路徑依副檔名判斷。
//   - http(s) 網址：已知影片網站交給 yt-dlp，其他當成網頁（內文太少時 pipeline 會再改試 yt-dlp）。
//   - 其他輸入（例如沒有 https:// 的 youtu.be/xxx）照舊交給 yt-dlp。
func Detect(input string) Kind {
	if !IsLocalPath(input) {
		lower := strings.ToLower(input)
		if (strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) && !IsVideoHost(input) {
			return Web
		}
		return Video
	}
	ext := strings.ToLower(filepath.Ext(input))
	if ext == ".pdf" {
		return PDF
	}
	for _, e := range MediaExts {
		if ext == e {
			return Media
		}
	}
	return Unsupported
}
