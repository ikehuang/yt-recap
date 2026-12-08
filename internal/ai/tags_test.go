package ai

import (
	"reflect"
	"strings"
	"testing"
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

func TestNormalizeTags(t *testing.T) {
	got := NormalizeTags([]string{"#Claude Code", "2024", "ai", "AI", "c++", "a/b", "-x-", "", "  "})
	want := []string{"Claude-Code", "ai", "c", "a/b", "x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestInstructionsAskForTags(t *testing.T) {
	if !strings.Contains(FindTemplate("study").Instructions(), "標籤：") {
		t.Fatal("版型指示應要求輸出標籤行")
	}
}
