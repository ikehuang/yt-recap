package ai

import "yt-recap/internal/source"

// wording 是提示詞裡依來源不同的用詞。
type wording struct {
	Intro  string // 「把下面的 ___ 整理成筆記」
	Thing  string // 影片／影音／文章／文件
	Text   string // 逐字稿／內文
	Same   string // 分段整合時的「同一支影片」
	Spoken bool   // 語音辨識結果，要修正同音錯字
	Cite   string // 引用出處的規則（PDF 標頁碼），沒有就是空字串
}

func wordsFor(k source.Kind) wording {
	switch k {
	case source.Media:
		return wording{Intro: "影音檔逐字稿", Thing: "影音", Text: "逐字稿", Same: "同一段影音", Spoken: true}
	case source.Web:
		return wording{Intro: "網頁文章內文", Thing: "文章", Text: "內文", Same: "同一篇文章"}
	case source.PDF:
		return wording{Intro: "PDF 文件內文", Thing: "文件", Text: "內文", Same: "同一份文件",
			Cite: "內文裡的「【第 N 頁】」是頁碼標記：重要的重點、數字與定義後面用「（p.N）」標出出處，方便回頭查原文；不要照抄頁碼標記本身。"}
	default:
		return wording{Intro: "YouTube 影片逐字稿", Thing: "影片", Text: "逐字稿", Same: "同一支影片", Spoken: true}
	}
}

// rules 是所有版型共用的規則。只用 Google 文件匯入時也能保留的 Markdown 元素。
func (w wording) rules() string {
	s := "規則：\n- 只根據" + w.Text + "內容，不要補充" + w.Text + "沒有的資訊。\n"
	if w.Spoken {
		s += "- 逐字稿是語音辨識結果，請依上下文修正同音錯字。\n"
	}
	if w.Cite != "" {
		s += "- " + w.Cite + "\n"
	}
	return s + `- 可以用 Markdown 表格、引用區塊（>）、粗體、編號清單與 emoji 小標提升可讀性。
- 不要使用 HTML、Mermaid 圖表，也不要用程式碼區塊包住整份筆記（上傳 Google 文件時會失去格式）。
- 直接輸出筆記，不要開場白或結語。
` + tagRule(w.Thing)
}
