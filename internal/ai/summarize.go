package ai

import (
	"context"
	"fmt"
	"strings"

	"yt-recap/internal/source"
)

// Meta 是來源資訊，放進提示詞讓 AI 有上下文。
type Meta struct {
	Kind    source.Kind
	Title   string
	Channel string // 影片的頻道，或文章／文件的作者
	Site    string // 網頁的網站名稱
	Pages   int    // PDF 頁數
	// Description 是影片說明或貼文內文（Facebook），只用來核對專有名詞拼法，可留空。
	Description string
	// Library 是輸出資料夾既有的標籤與筆記，只放進最後產生筆記的提示詞（分段整理不用）。
	Library Library
}

// maxDescription 限制說明文字長度，避免擠壓逐字稿的提示詞空間（Gemini 走命令列參數有上限）。
const maxDescription = 2000

func (m Meta) header() string {
	var h string
	switch m.Kind {
	case source.Web:
		h = "文章標題：" + m.Title + "\n"
		if m.Channel != "" {
			h += "作者：" + m.Channel + "\n"
		}
		if m.Site != "" {
			h += "網站：" + m.Site + "\n"
		}
	case source.PDF:
		h = "文件標題：" + m.Title + "\n"
		if m.Channel != "" {
			h += "作者：" + m.Channel + "\n"
		}
		if m.Pages > 0 {
			h += fmt.Sprintf("頁數：%d\n", m.Pages)
		}
	case source.Media:
		h = "檔案名稱：" + m.Title + "\n"
	default:
		h = fmt.Sprintf("影片標題：%s\n頻道：%s\n", m.Title, m.Channel)
	}
	d := strings.TrimSpace(m.Description)
	if d == "" {
		return h
	}
	if r := []rune(d); len(r) > maxDescription {
		d = string(r[:maxDescription]) + "…"
	}
	return h + "\n以下是發布者寫的影片說明，只用來核對人名、專案名稱、網址等專有名詞的正確拼法" +
		"（逐字稿是語音辨識結果，可能聽錯）；筆記內容仍以逐字稿為主，不要加入說明裡有、影片裡沒講的內容。\n" +
		"<影片說明>\n" + d + "\n</影片說明>\n"
}

// Summarize 依版型產生筆記。逐字稿太長時先分段整理，再整合成一份。
// onChunk 收到串流輸出；onStatus 收到目前進度說明。
func Summarize(ctx context.Context, p Provider, tmpl Template, meta Meta, transcript, workDir string,
	onChunk func(string), onStatus func(string)) (string, error) {

	w := wordsFor(meta.Kind)
	notesFormat := tmpl.Instructions(meta.Kind) + meta.Library.prompt()
	header := meta.header()
	maxChars, chunkChars := p.MaxChars, p.ChunkChars
	if maxChars <= 0 {
		maxChars = 45000
	}
	if chunkChars <= 0 || chunkChars > maxChars {
		chunkChars = maxChars * 2 / 3
	}

	if runeLen(transcript) <= maxChars {
		onStatus(fmt.Sprintf("由 %s 依「%s」版型整理筆記…", p.Name, tmpl.Name))
		return Run(ctx, p, notesFormat+"\n\n"+header+"\n<"+w.Text+">\n"+transcript+"\n</"+w.Text+">", workDir, onChunk)
	}

	parts := splitRunes(transcript, chunkChars)
	var partials []string
	for i, part := range parts {
		onStatus(fmt.Sprintf("%s較長，分段整理 %d / %d…", w.Text, i+1, len(parts)))
		fix := ""
		if w.Spoken {
			fix = "依上下文修正同音錯字。"
		}
		if w.Cite != "" {
			fix += w.Cite
		}
		prompt := fmt.Sprintf(`以下是一段長%s%s的第 %d / %d 部分。請用繁體中文（台灣用語）整理這一段的詳細重點：
保留重要數字、例子、步驟與專有名詞，依內容分小節，使用 Markdown。%s不要開場白。

%s
<%s第%d段>
%s
</%s第%d段>`, w.Thing, w.Text, i+1, len(parts), fix, header, w.Text, i+1, part, w.Text, i+1)
		out, err := Run(ctx, p, prompt, workDir, nil)
		if err != nil {
			return "", err
		}
		partials = append(partials, fmt.Sprintf("### 第 %d 段\n%s", i+1, out))
	}

	onStatus("整合各段筆記…")
	final := notesFormat + "\n\n注意：下面不是" + w.Text + "，而是" + w.Same + "依序分段整理好的重點，請把它們整合成一份完整筆記。\n\n" +
		header + "\n<分段重點>\n" + strings.Join(partials, "\n\n") + "\n</分段重點>"
	return Run(ctx, p, final, workDir, onChunk)
}

func runeLen(s string) int { return len([]rune(s)) }

// splitRunes 依字數切段，盡量在換行或句號處斷開。
func splitRunes(s string, size int) []string {
	r := []rune(s)
	var out []string
	for len(r) > 0 {
		if len(r) <= size {
			out = append(out, string(r))
			break
		}
		cut := size
		for i := size; i > size*3/4; i-- {
			if c := r[i]; c == '\n' || c == '。' || c == '.' || c == '！' || c == '？' {
				cut = i + 1
				break
			}
		}
		out = append(out, string(r[:cut]))
		r = r[cut:]
	}
	return out
}
