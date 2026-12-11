package ai

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Library 是輸出資料夾裡既有筆記的資訊，放進提示詞讓 AI 沿用既有標籤、挑出相關筆記（Obsidian 用）。
// 零值代表沒有既有筆記，提示詞不會多出任何內容。
type Library struct {
	Tags    []string // 既有主題標籤，常用的在前
	Notes   []string // 既有筆記檔名（不含 .md），新的在前；只有輸出資料夾在 Obsidian vault 裡才有
	Indexes []string // 主題索引頁（vault 根目錄 MOC 資料夾裡的筆記）
}

const (
	maxLibraryTags  = 40
	maxLibraryNotes = 50
	maxLinkName     = 40 // 檔名太長的筆記不列入，省提示詞空間
	indexFolder     = "MOC"
)

// fixedTags 是程式自動加的標籤，不需要 AI 沿用。
var fixedTags = map[string]bool{"yt-recap": true, "youtube": true, "facebook": true}

// LoadLibrary 讀取輸出資料夾（不含子資料夾）裡的 .md 筆記。
// 輸出資料夾在 Obsidian vault 裡（往上找得到 .obsidian）時，另外列出筆記檔名與 vault 的 MOC 索引頁，
// 讓 AI 產生 [[雙向連結]]；不在 vault 裡（例如 Google Drive）就只沿用標籤。
func LoadLibrary(outputDir string) Library {
	var lib Library
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return lib
	}
	type note struct {
		name string
		mod  int64
	}
	var notes []note
	count := map[string]int{}
	spelling := map[string]string{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".md") {
			continue
		}
		path := filepath.Join(outputDir, name)
		for _, t := range readFrontMatterTags(path) {
			k := strings.ToLower(t)
			if fixedTags[k] {
				continue
			}
			if _, ok := spelling[k]; !ok {
				spelling[k] = t
			}
			count[k]++
		}
		if info, err := e.Info(); err == nil {
			notes = append(notes, note{strings.TrimSuffix(name, filepath.Ext(name)), info.ModTime().UnixNano()})
		}
	}

	keys := make([]string, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if count[keys[i]] != count[keys[j]] {
			return count[keys[i]] > count[keys[j]]
		}
		return keys[i] < keys[j]
	})
	for i, k := range keys {
		if i == maxLibraryTags {
			break
		}
		lib.Tags = append(lib.Tags, spelling[k])
	}

	vault := findVault(outputDir)
	if vault == "" {
		return lib
	}
	sort.Slice(notes, func(i, j int) bool { return notes[i].mod > notes[j].mod })
	for _, n := range notes {
		if len(lib.Notes) == maxLibraryNotes {
			break
		}
		if Linkable(n.name) {
			lib.Notes = append(lib.Notes, n.name)
		}
	}
	if entries, err := os.ReadDir(filepath.Join(vault, indexFolder)); err == nil {
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() && strings.EqualFold(filepath.Ext(name), ".md") {
				if n := strings.TrimSuffix(name, filepath.Ext(name)); Linkable(n) {
					lib.Indexes = append(lib.Indexes, n)
				}
			}
		}
	}
	return lib
}

// Linkable 判斷檔名能不能放進 [[ ]]：Obsidian 會把 # ^ [ ] | 當成連結語法。
func Linkable(name string) bool {
	return name != "" && len([]rune(name)) <= maxLinkName && !strings.ContainsAny(name, "#^[]|")
}

// Has 判斷名稱是否在既有筆記或索引頁清單裡（AI 回傳的連結只接受清單內的名稱）。
func (l Library) Has(name string) bool {
	return l.IsIndex(name) || contains(l.Notes, name)
}

// IsIndex 判斷名稱是不是主題索引頁。
func (l Library) IsIndex(name string) bool { return contains(l.Indexes, name) }

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// prompt 是加在版型指示後面的說明：沿用既有標籤、從清單挑相關筆記。
func (l Library) prompt() string {
	var b strings.Builder
	if len(l.Tags) > 0 {
		b.WriteString("\n- 「標籤：」優先沿用下面「既有標籤」的寫法（大小寫與 - 都照抄）。同義詞不要另創新標籤，" +
			"例如已有「開源工具」就不要寫「開源」或「開源專案」。既有標籤都不適合時才新增。\n")
		b.WriteString("  既有標籤：" + strings.Join(l.Tags, "、") + "\n")
	}
	if len(l.Notes)+len(l.Indexes) > 0 {
		b.WriteString("- 在「標籤：」那行之前加一行「相關：」，從下面清單挑出：最合適的 1 個主題索引，" +
			"加上 0–3 篇內容真正相關的既有筆記。每個名稱用 [[ ]] 包起來、照清單原樣抄寫，不可自創清單沒有的名稱；" +
			"都不相關就寫「相關：無」。\n")
		if len(l.Indexes) > 0 {
			b.WriteString("  主題索引：" + strings.Join(l.Indexes, "／") + "\n")
		}
		if len(l.Notes) > 0 {
			b.WriteString("  既有筆記：\n")
			for _, n := range l.Notes {
				b.WriteString("  - " + n + "\n")
			}
		}
	}
	return b.String()
}

// readFrontMatterTags 讀 YAML front matter 裡的 tags 清單（只支援 yt-recap 與 Obsidian 常見的寫法）。
func readFrontMatterTags(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() || strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff")) != "---" {
		return nil
	}
	var tags []string
	inTags := false
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "---" {
			break
		}
		if v, ok := strings.CutPrefix(line, "tags:"); ok {
			inTags = true
			// tags: [a, b] 的寫法
			if v = strings.TrimSpace(v); strings.HasPrefix(v, "[") {
				for _, t := range strings.Split(strings.Trim(v, "[]"), ",") {
					tags = append(tags, unquote(t))
				}
				inTags = false
			}
			continue
		}
		if inTags {
			if t, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok {
				tags = append(tags, unquote(t))
				continue
			}
			inTags = false
		}
	}
	return NormalizeTags(tags)
}

func unquote(s string) string { return strings.Trim(strings.TrimSpace(s), `"'`) }

// findVault 往上找含有 .obsidian 資料夾的目錄（最多 6 層），找不到回傳空字串。
func findVault(dir string) string {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for i := 0; i < 6; i++ {
		if st, err := os.Stat(filepath.Join(dir, ".obsidian")); err == nil && st.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}
