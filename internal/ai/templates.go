package ai

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"yt-recap/internal/tools"
)

// Template 是摘要版型：決定筆記的段落結構與呈現方式。
// 內建版型寫在程式裡；自訂版型是 templates 資料夾裡的 .md 檔。
type Template struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Body        string `json:"body"`   // 版型說明，會放進提示詞
	Custom      bool   `json:"custom"` // 來自 templates 資料夾
	Path        string `json:"path,omitempty"`
}

// DefaultTemplateID 是預設版型（與舊版的格式相同）。
const DefaultTemplateID = "study"

// templatesDir 是自訂版型資料夾；測試時可替換。
var templatesDir = func() string { return filepath.Join(tools.AppDir(), "templates") }

// TemplatesDir 回傳自訂版型資料夾的路徑。
func TemplatesDir() string { return templatesDir() }

// 所有版型共用的規則。只用 Google 文件匯入時也能保留的 Markdown 元素。
const commonRules = `規則：
- 只根據逐字稿內容，不要補充逐字稿沒有的資訊。
- 逐字稿是語音辨識結果，請依上下文修正同音錯字。
- 可以用 Markdown 表格、引用區塊（>）、粗體、編號清單與 emoji 小標提升可讀性。
- 不要使用 HTML、Mermaid 圖表，也不要用程式碼區塊包住整份筆記（上傳 Google 文件時會失去格式）。
- 直接輸出筆記，不要開場白或結語。
` + tagRule

// BuiltinTemplates 回傳內建版型。
func BuiltinTemplates() []Template {
	return []Template{
		{
			ID: "study", Name: "學習筆記", Description: "完整的學習筆記：重點、詳細筆記、名詞、應用與思考題",
			Body: `# 一句話重點
## 重點摘要（5–8 點）
## 詳細筆記（依影片段落分小節，保留重要數字、例子、步驟）
## 關鍵名詞（用表格：名詞｜一句解釋）
## 可以實際應用的做法
## 延伸思考問題（3 題）`,
		},
		{
			ID: "quick", Name: "重點速覽", Description: "3 分鐘看完：一句話結論、5 個重點、一張總表",
			Body: `# 💡 一句話結論
（用一句話說出影片最重要的結論，粗體標出關鍵字）

## 🔑 5 個重點
（每點一行，開頭用一個貼切的 emoji，重點詞用粗體，每點不超過 40 字）

## 📊 一張表看懂
（用表格整理：主題｜重點｜數字或例子，3–6 列）

## ✅ 看完可以做的事
（2–3 個具體行動，用編號清單）`,
		},
		{
			ID: "cornell", Name: "康乃爾筆記", Description: "左欄提示問題、右欄筆記、底部總結，適合複習",
			Body: `# 康乃爾筆記：（影片主題）

## 筆記
（用兩欄表格：線索／問題｜筆記內容。依影片段落排列，8–15 列。
左欄寫成可以自我測驗的短問題或關鍵字；右欄寫具體重點，保留數字、例子與步驟。）

## 總結
（3–5 句話，用自己的話總結整支影片）

## 自我測驗
（5 題問答，問題用粗體，答案寫在下一行並以「答：」開頭）`,
		},
		{
			ID: "howto", Name: "教學步驟", Description: "操作手冊：準備事項、編號步驟、注意事項、檢查清單",
			Body: `# 🎯 目標
（看完能完成什麼，一句話）

## 🧰 需要準備
（工具、帳號、前置知識，用清單）

## 🪜 步驟
（用「### 步驟 1：…」分小節。每步寫清楚做什麼、在哪裡、預期結果。
有容易出錯的地方，用「> ⚠️ 注意：…」引用區塊提醒。）

## ❌ 常見錯誤與解法
（用表格：問題｜原因｜解法）

## ☑️ 完成檢查清單
（每項以「☐ 」開頭，一行一項）`,
		},
		{
			ID: "qa", Name: "問答複習卡", Description: "把內容變成問答卡與選擇題，適合考前複習",
			Body: `# 📚 複習重點
（3–5 點，用清單）

## 🃏 問答卡
（10–15 張。每張格式：
### Q1. 問題
**答：** 答案（1–3 句，保留關鍵數字或例子）
問題由淺到深排列。）

## ✏️ 選擇題（5 題）
（每題列出 A–D 四個選項）

## 答案與解析
（用表格：題號｜答案｜解析）`,
		},
		{
			ID: "talk", Name: "演講／訪談重點", Description: "適合演講、Podcast、訪談：論點、金句、觀點對照",
			Body: `# 🎙️ 核心訊息
（一句話說出講者最想傳達的事）

## 👤 講者與背景
（講者是誰、討論的脈絡；逐字稿沒提到就寫「影片未說明」）

## 🧭 主要論點
（依出現順序，用「### 論點 1：…」分小節，每個論點附上支持的理由、例子或數據）

## 💬 金句
（3–5 句，用引用區塊「> 」，盡量保留原話並修正錯字）

## ⚖️ 觀點對照
（用表格：議題｜講者觀點｜其他觀點或反面意見（逐字稿有提到才寫））

## 🤔 值得思考的問題（3 題）`,
		},
	}
}

// LoadTemplates 回傳內建版型加上自訂版型（自訂的依檔名排序）。
func LoadTemplates() []Template {
	list := BuiltinTemplates()
	entries, err := os.ReadDir(templatesDir())
	if err != nil {
		return list
	}
	var custom []Template
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.EqualFold(filepath.Ext(name), ".md") || strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(templatesDir(), name)
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		t := parseTemplate(strings.TrimSuffix(name, filepath.Ext(name)), string(b))
		if strings.TrimSpace(t.Body) == "" {
			continue
		}
		t.Path = path
		custom = append(custom, t)
	}
	sort.Slice(custom, func(i, j int) bool { return custom[i].ID < custom[j].ID })
	return append(list, custom...)
}

// FindTemplate 依 ID 找版型；找不到時用預設版型。
func FindTemplate(id string) Template {
	all := LoadTemplates()
	for _, t := range all {
		if t.ID == id {
			return t
		}
	}
	return all[0]
}

// parseTemplate 讀取自訂版型。檔案開頭可以有：
//
//	---
//	name: 名稱
//	description: 說明
//	---
//
// 沒有的話名稱就是檔名。
func parseTemplate(base, text string) Template {
	t := Template{ID: "custom:" + base, Name: base, Custom: true}
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\ufeff")
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		if head, body, ok := strings.Cut(rest, "\n---"); ok {
			for _, line := range strings.Split(head, "\n") {
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					k, v, ok = strings.Cut(line, "：")
				}
				if !ok {
					continue
				}
				v = strings.TrimSpace(v)
				switch strings.ToLower(strings.TrimSpace(k)) {
				case "name":
					if v != "" {
						t.Name = v
					}
				case "description":
					t.Description = v
				}
			}
			text = strings.TrimPrefix(body, "\n")
		}
	}
	t.Body = strings.TrimSpace(text)
	return t
}

// Instructions 把版型組成完整的格式指示。
func (t Template) Instructions() string {
	return "請用繁體中文（台灣用語）把下面的 YouTube 影片逐字稿整理成筆記，使用 Markdown，格式如下：\n\n" +
		strings.TrimSpace(t.Body) + "\n\n" + commonRules
}

// ExampleTemplate 是第一次開啟自訂版型資料夾時放進去的範例。
const ExampleTemplate = `---
name: 範例：我的版型
description: 複製這個檔案改成你要的格式，存檔後回到 app 重新選擇版型
---
# 📌 這支影片在講什麼
（2–3 句話）

## 🔑 重點
（5 點，每點開頭用 emoji，重點詞用粗體）

## 📊 整理表
（用表格：項目｜說明｜例子）

## 📝 我可以怎麼用
（3 個具體做法）
`
