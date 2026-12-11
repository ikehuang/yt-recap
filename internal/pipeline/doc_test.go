package pipeline

import (
	"strings"
	"testing"
	"time"

	"yt-recap/internal/ai"
	"yt-recap/internal/source"
	"yt-recap/internal/web"
)

func TestBuildDocVideoEmbed(t *testing.T) {
	info := videoInfo{ID: "dQw4w9WgXcQ", Title: "標題 [官方]", Channel: "頻道", Duration: 60}
	doc, _ := buildDoc(info.content("https://youtu.be/dQw4w9WgXcQ", "Whisper", ""), "Claude", "學習筆記", "# 摘要", false, time.Now(), ai.Library{})
	_, doc, _ = strings.Cut(doc, "---\n\n") // 略過 front matter（含 aliases）
	want := "[![標題 \\[官方\\]](https://img.youtube.com/vi/dQw4w9WgXcQ/hqdefault.jpg)](https://www.youtube.com/watch?v=dQw4w9WgXcQ)\n\n> 來源："
	if !strings.HasPrefix(doc, want) {
		t.Fatalf("文件開頭不對：\n%s", doc)
	}
	if videoEmbed(Content{}) != "" {
		t.Fatal("沒有影片 ID 時不應產生封面")
	}
}

func TestParseInfoFacebook(t *testing.T) {
	out := "1202861039348259\n9.6K views · 277 reactions | 抽屜裡那支舊手機，可以變成桌上的儀表板。 來源寫有 151 個小工具。 | AI 值班中\n117.699\nAI 值班中\nFacebook\n"
	out += `"第一行\n第二行 github.com/ersinkoc/phonebox"` + "\n"
	info, err := parseInfo(out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "抽屜裡那支舊手機，可以變成桌上的儀表板。 來源寫有 151 個小工具。" {
		t.Fatalf("標題清理不對：%q", info.Title)
	}
	if info.Channel != "AI 值班中" || info.Extractor != "Facebook" || info.ID != "1202861039348259" {
		t.Fatalf("欄位不對：%+v", info)
	}
	if videoEmbed(info.content("u", "", "")) != "" {
		t.Fatal("Facebook 不應產生 YouTube 封面")
	}
	if info.Description != "第一行\n第二行 github.com/ersinkoc/phonebox" {
		t.Fatalf("說明解析不對：%q", info.Description)
	}
	if info.siteName() != "Facebook" {
		t.Fatal(info.siteName())
	}
}

func TestParseInfoYouTube(t *testing.T) {
	info, err := parseInfo("dQw4w9WgXcQ\n標題 | 有直線\n60\n頻道\nYoutube\nnull\n")
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "標題 | 有直線" || info.Channel != "頻道" || !info.isYouTube() || info.Description != "" {
		t.Fatalf("YouTube 標題不應被清理：%+v", info)
	}
	if _, err := parseInfo("a\nb\nc\nd\ne\n"); err == nil {
		t.Fatal("行數不足應回傳錯誤")
	}
}

func TestCleanTitleLong(t *testing.T) {
	long := strings.Repeat("很長的貼文內容沒有句點", 10)
	got := cleanTitle(long, "")
	if r := []rune(got); len(r) != 61 || !strings.HasSuffix(got, "…") {
		t.Fatalf("過長標題應截短到 60 字加刪節號：%q", got)
	}
}

func TestBuildDocFrontMatter(t *testing.T) {
	info := videoInfo{ID: "abc", Title: `說 "AI" 的影片`, Channel: "頻道", Duration: 65}
	summary := "# 重點\n內容\n\n---\n標籤：#AI #Claude Code #學習方法 #2024 #ai"
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	doc, name := buildDoc(info.content("https://youtu.be/abc", "Whisper", ""), "Claude", "學習筆記", summary, false, now, ai.Library{})
	want := `---
title: "說 \"AI\" 的影片"
type: video
source: "https://youtu.be/abc"
channel: "頻道"
duration: "1:05"
transcript: "Whisper"
provider: "Claude"
template: "學習筆記"
created: 2026-12-08
aliases:
  - "說 \"AI\" 的影片"
tags:
  - "yt-recap"
  - "youtube"
  - "AI"
  - "Claude"
  - "Code"
  - "學習方法"
---

`
	if !strings.HasPrefix(doc, want) {
		t.Fatalf("front matter 不對：\n%s", doc)
	}
	if strings.Contains(doc, "標籤：") || !strings.HasSuffix(doc, "內容\n") {
		t.Fatalf("標籤行與分隔線應從內文移除：\n%s", doc)
	}

	if name != "說 _AI_ 的影片" {
		t.Fatalf("檔名不對：%q", name)
	}

	fb, _ := buildDoc(videoInfo{Extractor: "Facebook"}.content("u", "", ""), "", "", "沒有標籤", false, now, ai.Library{})
	if !strings.Contains(fb, "  - \"facebook\"\n---") || !strings.HasSuffix(fb, "沒有標籤\n") {
		t.Fatalf("Facebook 網站標籤不對：\n%s", fb)
	}
}

func TestBuildDocShortTitleAndRelated(t *testing.T) {
	info := videoInfo{ID: "x", Title: "眼藥水一定要放冰箱嗎？（#黃奕修醫師）#Shorts #醫師來解答", Channel: "頻道"}
	lib := ai.Library{Notes: []string{"舊筆記", "另一篇"}, Indexes: []string{"眼科", "專案"}}
	summary := "# 重點\n內容\n\n短標題：眼藥水怎麼保存\n相關：[[眼科]] [[舊筆記|顯示]] [[不存在]] [[舊筆記]]\n標籤：#眼科 #開源"
	doc, name := buildDoc(info.content("u", "Whisper", "逐字稿"), "Claude", "重點速覽", summary, true, time.Now(), lib)
	if name != "眼藥水怎麼保存" {
		t.Fatalf("應以短標題當檔名：%q", name)
	}
	for _, want := range []string{
		"aliases:\n  - \"眼藥水一定要放冰箱嗎？（#黃奕修醫師）#Shorts #醫師來解答\"\n",
		"  - \"眼科\"\n  - \"開源工具\"\n---",
		"內容\n\n---\n## 🔗 相關筆記\n- 主題索引：[[眼科]]\n- [[舊筆記]]\n\n---\n\n## 完整逐字稿",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("缺少 %q：\n%s", want, doc)
		}
	}
	if strings.Contains(doc, "不存在") || strings.Contains(doc, "短標題") || strings.Contains(doc, "相關：") {
		t.Fatalf("附加行應移除、清單外的連結應丟掉：\n%s", doc)
	}
}

func TestNoteName(t *testing.T) {
	cases := []struct{ title, short, want string }{
		{"眼藥水一定要放冰箱嗎？（#黃奕修醫師）#Shorts #醫師來解答", "", "眼藥水一定要放冰箱嗎？"},
		{"1204 五款外挂强化 Claude Code 开发能力终稿-15.mp4", "", "1204 五款外挂强化 Claude Code 开发能力终稿-15"},
		{"很長的原標題", "五款外掛強化 Claude Code", "五款外掛強化 Claude Code"},
		{"原標題 [官方]", "短", "原標題 官方"},               // 短標題太短不採用
		{"原標題", "用 a|b 與 #tag 的標題", "用 ab 與 的標題"}, // 連結語法字元拿掉
	}
	for _, c := range cases {
		if got := noteName(c.title, c.short); got != c.want {
			t.Errorf("noteName(%q, %q) = %q，想要 %q", c.title, c.short, got, c.want)
		}
	}
}

func TestBuildDocTextSource(t *testing.T) {
	c := Content{Kind: source.Web, Title: "一篇文章", Author: "作者", SiteName: "某網站", Source: "https://example.com/a",
		Text: "內文", TextSource: "網頁內文"}
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	doc, _ := buildDoc(c, "Claude", "學習筆記", "# 重點\n標籤：#閱讀", false, now, ai.Library{})
	want := `---
title: "一篇文章"
type: web
source: "https://example.com/a"
author: "作者"
site: "某網站"
provider: "Claude"
template: "學習筆記"
created: 2026-12-12
tags:
  - "yt-recap"
  - "web"
  - "閱讀"
---

> 來源：https://example.com/a
> 作者：作者｜網站：某網站｜內文：網頁內文｜摘要：Claude｜版型：學習筆記｜整理日期：2026-12-12

# 重點
`
	if doc != want {
		t.Fatalf("網頁筆記不對：\n%s", doc)
	}
	pdf, _ := buildDoc(Content{Kind: source.PDF, Title: "文件", Pages: 3, TextSource: "PDF 文字"}, "", "", "x", false, now, ai.Library{})
	if !strings.Contains(pdf, "pages: 3\n") || !strings.Contains(pdf, "  - \"pdf\"\n") || strings.Contains(pdf, "duration") {
		t.Fatalf("PDF 屬性不對：\n%s", pdf)
	}
}

func TestStepsFor(t *testing.T) {
	if got := StepsFor(source.Video); len(got) != 7 || got[0] != StepInfo || got[6] != StepSave {
		t.Fatalf("影片步驟不對：%v", got)
	}
}

func TestBuildDocMedia(t *testing.T) {
	c := mediaContent("/Users/me/講座.mp3", "講座", 125, "逐字稿內容")
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	doc, name := buildDoc(c, "Claude", "學習筆記", "# 重點\n短標題：一場關於學習的講座\n標籤：#學習", true, now, ai.Library{})
	for _, want := range []string{
		"type: media\nsource: \"/Users/me/講座.mp3\"\nduration: \"2:05\"\ntranscript: \"Whisper\"\n",
		"  - \"yt-recap\"\n  - \"media\"\n  - \"學習\"\n",
		"> 長度：2:05｜逐字稿：Whisper｜摘要：Claude",
		"## 完整逐字稿\n\n逐字稿內容\n",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("缺少 %q：\n%s", want, doc)
		}
	}
	if strings.Contains(doc, "channel:") || strings.Contains(doc, "頻道：") || strings.Contains(doc, "img.youtube.com") {
		t.Fatalf("本機影音不應有頻道或封面：\n%s", doc)
	}
	if name != "一場關於學習的講座" {
		t.Fatalf("檔名不對：%q", name)
	}
	if got := StepsFor(source.Media); strings.Join(got, ",") != "read,convert,transcribe,summarize,save" {
		t.Fatalf("本機影音步驟不對：%v", got)
	}
}

func TestExpandHome(t *testing.T) {
	if got := expandHome("/abs/a.mp3"); got != "/abs/a.mp3" {
		t.Fatal(got)
	}
	if got := expandHome("~/a.mp3"); strings.HasPrefix(got, "~") {
		t.Fatalf("~ 沒有展開：%q", got)
	}
}

func TestWebContent(t *testing.T) {
	c := webContent("https://example.com/a", web.Article{Title: "標題", Byline: "作者", SiteName: "網站", Markdown: "內文"})
	if c.Kind != source.Web || c.Site != "web" || c.Author != "作者" || c.SiteName != "網站" || c.TextSource != "網頁內文" {
		t.Fatalf("網頁內容欄位不對：%+v", c)
	}
	if got := StepsFor(source.Web); strings.Join(got, ",") != "fetch,extract,summarize,save" {
		t.Fatalf("網頁步驟不對：%v", got)
	}
	if webID("https://a") == webID("https://b") || !strings.HasPrefix(webID("x"), "web-") {
		t.Fatal("webID 不對")
	}
}
