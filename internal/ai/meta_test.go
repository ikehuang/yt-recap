package ai

import (
	"strings"
	"testing"
)

func TestMetaHeader(t *testing.T) {
	h := Meta{Title: "標題", Channel: "頻道"}.header()
	if strings.Contains(h, "影片說明") {
		t.Fatalf("沒有說明時不應出現說明區塊：%s", h)
	}
	h = Meta{Title: "標題", Channel: "頻道", Description: "github.com/ersinkoc/phonebox"}.header()
	if !strings.Contains(h, "<影片說明>\ngithub.com/ersinkoc/phonebox\n</影片說明>") {
		t.Fatalf("說明沒放進提示詞：%s", h)
	}
	h = Meta{Description: strings.Repeat("字", maxDescription+500)}.header()
	if n := strings.Count(h, "字"); n > maxDescription+20 {
		t.Fatalf("說明應截短，實際 %d 字", n)
	}
}
