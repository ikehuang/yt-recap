package pipeline

import (
	"strings"
	"testing"
)

func TestBuildDocVideoEmbed(t *testing.T) {
	info := videoInfo{ID: "dQw4w9WgXcQ", Title: "標題 [官方]", Channel: "頻道", Duration: 60}
	doc := buildDoc("https://youtu.be/dQw4w9WgXcQ", info, "Whisper", "Claude", "學習筆記", "# 摘要", "", false)
	want := "[![標題 \\[官方\\]](https://img.youtube.com/vi/dQw4w9WgXcQ/hqdefault.jpg)](https://www.youtube.com/watch?v=dQw4w9WgXcQ)\n\n> 來源："
	if !strings.HasPrefix(doc, want) {
		t.Fatalf("文件開頭不對：\n%s", doc)
	}
	if videoEmbed(videoInfo{}) != "" {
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
	if videoEmbed(info) != "" {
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
