package ai

import (
	"context"
	"fmt"
	"strings"
)

// Meta 是影片資訊，放進提示詞讓 AI 有上下文。
type Meta struct {
	Title   string
	Channel string
}

// Summarize 依版型產生筆記。逐字稿太長時先分段整理，再整合成一份。
// onChunk 收到串流輸出；onStatus 收到目前進度說明。
func Summarize(ctx context.Context, p Provider, tmpl Template, meta Meta, transcript, workDir string,
	onChunk func(string), onStatus func(string)) (string, error) {

	notesFormat := tmpl.Instructions()
	header := fmt.Sprintf("影片標題：%s\n頻道：%s\n", meta.Title, meta.Channel)
	maxChars, chunkChars := p.MaxChars, p.ChunkChars
	if maxChars <= 0 {
		maxChars = 45000
	}
	if chunkChars <= 0 || chunkChars > maxChars {
		chunkChars = maxChars * 2 / 3
	}

	if runeLen(transcript) <= maxChars {
		onStatus(fmt.Sprintf("由 %s 依「%s」版型整理筆記…", p.Name, tmpl.Name))
		return Run(ctx, p, notesFormat+"\n\n"+header+"\n<逐字稿>\n"+transcript+"\n</逐字稿>", workDir, onChunk)
	}

	parts := splitRunes(transcript, chunkChars)
	var partials []string
	for i, part := range parts {
		onStatus(fmt.Sprintf("逐字稿較長，分段整理 %d / %d…", i+1, len(parts)))
		prompt := fmt.Sprintf(`以下是一段長影片逐字稿的第 %d / %d 部分。請用繁體中文（台灣用語）整理這一段的詳細重點：
保留重要數字、例子、步驟與專有名詞，依內容分小節，使用 Markdown。依上下文修正同音錯字。不要開場白。

%s
<逐字稿第%d段>
%s
</逐字稿第%d段>`, i+1, len(parts), header, i+1, part, i+1)
		out, err := Run(ctx, p, prompt, workDir, nil)
		if err != nil {
			return "", err
		}
		partials = append(partials, fmt.Sprintf("### 第 %d 段\n%s", i+1, out))
	}

	onStatus("整合各段筆記…")
	final := notesFormat + "\n\n注意：下面不是逐字稿，而是同一支影片依序分段整理好的重點，請把它們整合成一份完整筆記。\n\n" +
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
