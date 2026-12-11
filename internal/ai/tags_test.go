package ai

import (
	"reflect"
	"strings"
	"testing"
	"yt-recap/internal/source"
)

func TestSplitTags(t *testing.T) {
	cases := []struct {
		in, body string
		tags     []string
	}{
		{"# A\n內容\n\n標籤：#AI #學習 方法\n\n", "# A\n內容", []string{"AI", "學習", "方法"}},
		{"內容\n---\n**標籤**: #Claude-Code、#提示詞", "內容", []string{"Claude-Code", "提示詞"}},
		{"內容\nTags: #go, #wails", "內容", []string{"go", "wails"}},
		{"內容\n🏷️ 標籤：#一 #二", "內容", []string{"一", "二"}},
		{"沒有標籤\n最後一行", "沒有標籤\n最後一行", nil},
		{"標籤：在中間\n內容", "標籤：在中間\n內容", nil},
	}
	for _, c := range cases {
		body, tags := SplitTags(c.in)
		if body != c.body || !reflect.DeepEqual(tags, c.tags) {
			t.Errorf("SplitTags(%q) = %q, %q；想要 %q, %q", c.in, body, tags, c.body, c.tags)
		}
	}
}

func TestSplitTrailer(t *testing.T) {
	in := "# A\n內容\n\n---\n**短標題**：「眼藥水怎麼保存」\n相關：[[眼科]] [[舊筆記|別名]]、[[另一篇#小節]]\n\n標籤：#眼科 #Skills"
	body, tr := SplitTrailer(in)
	if body != "# A\n內容" {
		t.Fatalf("body = %q", body)
	}
	if tr.ShortTitle != "眼藥水怎麼保存" || !reflect.DeepEqual(tr.Related, []string{"眼科", "舊筆記", "另一篇"}) ||
		!reflect.DeepEqual(tr.Tags, []string{"眼科", "AI-Skill"}) {
		t.Fatalf("trailer = %+v", tr)
	}
	if b, tr := SplitTrailer("內容\n相關：無\n標籤：#a"); b != "內容" || tr.Related != nil {
		t.Fatalf("相關：無 → %q %+v", b, tr)
	}
	if b, tr := SplitTrailer("內容\n最後一行"); b != "內容\n最後一行" || tr.ShortTitle != "" {
		t.Fatal("沒有附加行時應原文照回")
	}
}

func TestNormalizeTagsSynonyms(t *testing.T) {
	got := NormalizeTags([]string{"開源", "開源專案", "開源工具", "multi-agent", "Agent-Skills", "AI外掛"})
	want := []string{"開源工具", "AI-Agent", "AI-Skill", "AI工具"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestNormalizeTags(t *testing.T) {
	got := NormalizeTags([]string{"#Claude Code", "2024", "ai", "AI", "c++", "a/b", "-x-", "", "  "})
	want := []string{"Claude-Code", "ai", "c", "a/b", "x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestInstructionsAskForTags(t *testing.T) {
	ins := FindTemplate("study").Instructions(source.Video)
	if !strings.Contains(ins, "標籤：") || !strings.Contains(ins, "短標題：") {
		t.Fatal("版型指示應要求輸出短標題與標籤行")
	}
}
