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
