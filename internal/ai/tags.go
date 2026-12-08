package ai

import (
	"strings"
	"unicode"
)

// tagRule 要求 AI 在筆記最後一行附上主題標籤，存檔時會移到 YAML front matter（Obsidian 用）。
const tagRule = `- 最後一行輸出「標籤：」加上 3–8 個主題標籤，每個以 # 開頭、用空格分隔，例如：標籤：#AI #Claude-Code #學習方法
  標籤用繁體中文或通用的英文名詞，標籤內不可有空格（用 - 連接），不要純數字。這一行之後不要再有其他內容。`

// SplitTags 從 AI 輸出中取出最後的「標籤：」行，回傳去掉該行的筆記與整理過的標籤。
// 找不到標籤行時原文照回、標籤為空。
func SplitTags(summary string) (string, []string) {
	lines := strings.Split(strings.TrimRight(summary, "\r\n\t "), "\n")
	i := len(lines) - 1
	for i >= 0 && strings.TrimSpace(lines[i]) == "" {
		i--
	}
	if i < 0 {
		return summary, nil
	}
	rest, ok := cutTagPrefix(lines[i])
	if !ok {
		return summary, nil
	}
	tags := NormalizeTags(strings.FieldsFunc(rest, func(r rune) bool {
		return unicode.IsSpace(r) || r == ',' || r == '，' || r == '、' || r == '#'
	}))
	// 標籤行前面常有空行或分隔線，一併拿掉
	for i--; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" && s != "---" && s != "***" && s != "___" {
			break
		}
	}
	return strings.Join(lines[:i+1], "\n"), tags
}

// cutTagPrefix 辨識「標籤：」「**標籤**:」「Tags:」等開頭。
func cutTagPrefix(line string) (string, bool) {
	s := strings.TrimSpace(line)
	s = strings.TrimLeft(s, "-*>🏷️ \t")
	for _, p := range []string{"標籤", "Tags", "tags", "TAGS"} {
		if rest, ok := strings.CutPrefix(s, p); ok {
			rest = strings.TrimLeft(rest, "*")
			for _, sep := range []string{"：", ":"} {
				if r, ok := strings.CutPrefix(strings.TrimSpace(rest), sep); ok {
					return strings.TrimLeft(r, "* "), true
				}
			}
		}
	}
	return "", false
}

// NormalizeTags 把標籤整理成 Obsidian 接受的格式：去掉 #、空白換成 -、
// 只留文字、數字、_、-、/，丟掉純數字與重複的標籤（不分大小寫）。
func NormalizeTags(raw []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range raw {
		t = strings.Join(strings.Fields(strings.TrimLeft(strings.TrimSpace(t), "#")), "-")
		t = strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || r == '_' || r == '-' || r == '/' {
				return r
			}
			return -1
		}, t)
		t = strings.Trim(t, "-/")
		if t == "" || strings.IndexFunc(t, func(r rune) bool { return !unicode.IsDigit(r) }) < 0 {
			continue
		}
		k := strings.ToLower(t)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, t)
	}
	return out
}
