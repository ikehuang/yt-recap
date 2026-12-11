package ai

import (
	"regexp"
	"strings"
	"unicode"
)

// tagRule 要求 AI 在筆記最後附上短標題與主題標籤，存檔時會移到 YAML front matter（Obsidian 用），不留在內文。
// 版型指示會再加上 Library.prompt()：沿用既有標籤、在「標籤：」前加「相關：」行。
func tagRule(thing string) string {
	return `- 筆記最後依序輸出下面兩行（存檔時會移到檔案屬性，不會留在內文）：
  短標題：8–24 字的繁體中文標題，概括` + thing + `主題，會當作檔名。不要 emoji、不要副檔名（如 .mp4），不要 # [ ] | ^ : / 等符號，不要「#Shorts」之類的 hashtag。
  標籤：3–8 個主題標籤，每個以 # 開頭、用空格分隔，例如：標籤：#AI #Claude-Code #學習方法
  標籤用繁體中文或通用的英文名詞，標籤內不可有空格（用 - 連接），不要純數字。「標籤：」這一行之後不要再有其他內容。`
}

// Trailer 是 AI 輸出最後幾行的附加資訊。
type Trailer struct {
	ShortTitle string   // 短標題（當檔名），沒給就是空字串
	Related    []string // 「相關：」行裡 [[ ]] 包住的名稱，未驗證
	Tags       []string // 已整理過的標籤
}

// SplitTrailer 從 AI 輸出的結尾取出「標籤：」「相關：」「短標題：」行（順序不拘、可夾空行或分隔線），
// 回傳去掉這些行的筆記。結尾沒有這些行時原文照回。
func SplitTrailer(summary string) (string, Trailer) {
	var tr Trailer
	lines := strings.Split(strings.TrimRight(summary, "\r\n\t "), "\n")
	end := len(lines) // lines[end:] 是已處理的附加行
	for i := len(lines) - 1; i >= 0; i-- {
		s := strings.TrimSpace(lines[i])
		if s == "" || s == "---" || s == "***" || s == "___" {
			continue
		}
		key, rest, ok := cutTrailerPrefix(s)
		if !ok {
			break
		}
		switch key {
		case "tags":
			if tr.Tags != nil {
				break
			}
			tr.Tags = NormalizeTags(strings.FieldsFunc(rest, func(r rune) bool {
				return unicode.IsSpace(r) || r == ',' || r == '，' || r == '、' || r == '#'
			}))
			if tr.Tags == nil {
				tr.Tags = []string{}
			}
		case "related":
			for _, m := range wikiLink.FindAllStringSubmatch(rest, -1) {
				if n := strings.TrimSpace(m[1]); n != "" {
					tr.Related = append(tr.Related, n)
				}
			}
		case "title":
			tr.ShortTitle = strings.Trim(strings.TrimSpace(rest), "「」\"'*")
		}
		end = i
	}
	if end == len(lines) {
		return summary, Trailer{}
	}
	if len(tr.Tags) == 0 {
		tr.Tags = nil
	}
	// 附加行前面常有空行或分隔線，一併拿掉
	i := end - 1
	for ; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" && s != "---" && s != "***" && s != "___" {
			break
		}
	}
	return strings.Join(lines[:i+1], "\n"), tr
}

// wikiLink 擷取 [[名稱]] 或 [[名稱|顯示文字]] 的名稱。
var wikiLink = regexp.MustCompile(`\[\[([^\]|#]+)(?:[|#][^\]]*)?\]\]`)

// SplitTags 從 AI 輸出中取出最後的「標籤：」等附加行，回傳去掉附加行的筆記與整理過的標籤。
// 找不到時原文照回、標籤為空。
func SplitTags(summary string) (string, []string) {
	body, tr := SplitTrailer(summary)
	return body, tr.Tags
}

// cutTrailerPrefix 辨識「標籤：」「**標籤**:」「Tags:」「相關：」「短標題：」等開頭，回傳種類（tags/related/title）與其後內容。
func cutTrailerPrefix(line string) (string, string, bool) {
	s := strings.TrimSpace(line)
	s = strings.TrimLeft(s, "-*>🏷️🔗📌 \t")
	for _, p := range []struct{ word, key string }{
		{"標籤", "tags"}, {"Tags", "tags"}, {"tags", "tags"}, {"TAGS", "tags"},
		{"相關筆記", "related"}, {"相關", "related"}, {"Related", "related"},
		{"短標題", "title"}, {"檔名", "title"},
	} {
		if rest, ok := strings.CutPrefix(s, p.word); ok {
			rest = strings.TrimLeft(rest, "*")
			for _, sep := range []string{"：", ":"} {
				if r, ok := strings.CutPrefix(strings.TrimSpace(rest), sep); ok {
					return p.key, strings.TrimLeft(r, "* "), true
				}
			}
		}
	}
	return "", "", false
}

// synonyms 把常見的同義標籤統一成一種寫法（key 用小寫），避免 Obsidian 標籤面板出現好幾個同義標籤。
var synonyms = map[string]string{
	"開源": "開源工具", "開源專案": "開源工具", "開源軟體": "開源工具", "open-source": "開源工具", "opensource": "開源工具",
	"ai外掛": "AI工具", "ai工具推薦": "AI工具", "ai-tools": "AI工具",
	"skill": "AI-Skill", "skills": "AI-Skill", "agent-skills": "AI-Skill", "agent-skill": "AI-Skill", "claude-skills": "AI-Skill", "ai-skills": "AI-Skill",
	"multi-agent": "AI-Agent", "ai-agents": "AI-Agent", "ai代理": "AI-Agent", "agent": "AI-Agent", "agents": "AI-Agent",
	"claudecode": "Claude-Code", "claude-code-cli": "Claude-Code",
	"ai自動化": "自動化",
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
		if c, ok := synonyms[strings.ToLower(t)]; ok {
			t = c
		}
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
