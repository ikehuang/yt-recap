package ai

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"yt-recap/internal/source"
)

func useTemplatesDir(t *testing.T, dir string) {
	old := templatesDir
	templatesDir = func() string { return dir }
	t.Cleanup(func() { templatesDir = old })
}

func TestBuiltinTemplates(t *testing.T) {
	seen := map[string]bool{}
	for _, tp := range BuiltinTemplates() {
		if tp.ID == "" || tp.Name == "" || strings.TrimSpace(tp.Body) == "" {
			t.Errorf("版型資料不完整：%+v", tp)
		}
		if seen[tp.ID] {
			t.Errorf("重複的 ID：%s", tp.ID)
		}
		seen[tp.ID] = true
	}
	if BuiltinTemplates()[0].ID != DefaultTemplateID {
		t.Errorf("第一個內建版型應該是預設版型")
	}
}

func TestLoadCustomTemplates(t *testing.T) {
	dir := t.TempDir()
	useTemplatesDir(t, dir)
	files := map[string]string{
		"b-plain.md": "## 重點\n（5 點）\n",
		"a-front.md": "\ufeff---\r\nname: 我的版型\r\ndescription：說明文字\r\n---\r\n# 標題\r\n",
		"empty.md":   "---\nname: 空的\n---\n   \n",
		"note.txt":   "不是 md",
		".hidden.md": "# 隱藏",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	all := LoadTemplates()
	custom := all[len(BuiltinTemplates()):]
	if len(custom) != 2 {
		t.Fatalf("自訂版型數量 = %d，想要 2：%+v", len(custom), custom)
	}
	a, b := custom[0], custom[1]
	if a.ID != "custom:a-front" || a.Name != "我的版型" || a.Description != "說明文字" || a.Body != "# 標題" || !a.Custom {
		t.Errorf("front matter 解析錯誤：%+v", a)
	}
	if b.ID != "custom:b-plain" || b.Name != "b-plain" || !strings.HasPrefix(b.Body, "## 重點") {
		t.Errorf("沒有 front matter 的版型解析錯誤：%+v", b)
	}

	if got := FindTemplate("custom:b-plain"); got.Path != filepath.Join(dir, "b-plain.md") {
		t.Errorf("FindTemplate 自訂版型 = %+v", got)
	}
	if got := FindTemplate("不存在"); got.ID != DefaultTemplateID {
		t.Errorf("找不到時應該用預設版型，得到 %s", got.ID)
	}
}

func TestInstructions(t *testing.T) {
	useTemplatesDir(t, filepath.Join(t.TempDir(), "none"))
	s := FindTemplate("quick").Instructions(source.Video)
	for _, want := range []string{"繁體中文", "一句話結論", "不要使用 HTML", "修正同音錯字"} {
		if !strings.Contains(s, want) {
			t.Errorf("提示詞缺少 %q", want)
		}
	}
}
