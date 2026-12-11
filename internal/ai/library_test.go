package ai

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadLibrary(t *testing.T) {
	vault := t.TempDir()
	study := filepath.Join(vault, "Study")
	for _, d := range []string{".obsidian", "Study", "MOC"} {
		if err := os.MkdirAll(filepath.Join(vault, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, s string) {
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(study, "甲.md"), "---\ntitle: 甲\ntags:\n  - \"yt-recap\"\n  - \"Claude-Code\"\n  - \"開源\"\n---\n內容")
	write(filepath.Join(study, "乙.md"), "---\ntags: [Claude-Code, 眼科]\n---\n")
	write(filepath.Join(study, "有#號的筆記.md"), "---\ntags:\n  - x\n---\n")
	write(filepath.Join(study, "不是筆記.txt"), "")
	write(filepath.Join(vault, "MOC", "眼科.md"), "")

	lib := LoadLibrary(study)
	if strings.Join(lib.Tags, ",") != "Claude-Code,x,眼科,開源工具" {
		t.Fatalf("tags = %q", lib.Tags)
	}
	if len(lib.Notes) != 2 || !lib.Has("甲") || lib.Has("有#號的筆記") || !lib.IsIndex("眼科") {
		t.Fatalf("notes/indexes = %q %q", lib.Notes, lib.Indexes)
	}
	p := lib.prompt()
	for _, want := range []string{"既有標籤：Claude-Code、x、眼科、開源工具", "主題索引：眼科", "  - 甲\n", "相關："} {
		if !strings.Contains(p, want) {
			t.Fatalf("提示詞缺少 %q：\n%s", want, p)
		}
	}

	// 不在 vault 裡：只沿用標籤，不列筆記
	plain := t.TempDir()
	write(filepath.Join(plain, "甲.md"), "---\ntags:\n  - AI\n---\n")
	lib = LoadLibrary(plain)
	if len(lib.Notes) != 0 || len(lib.Indexes) != 0 || strings.Contains(lib.prompt(), "相關：") || lib.Tags[0] != "AI" {
		t.Fatalf("非 vault 不應列筆記：%+v", lib)
	}
	if (Library{}).prompt() != "" {
		t.Fatal("空資料夾不應多出提示詞")
	}
}
