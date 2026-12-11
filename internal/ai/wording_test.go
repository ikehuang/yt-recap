package ai

import (
	"strings"
	"testing"

	"yt-recap/internal/source"
)

func TestInstructionsByKind(t *testing.T) {
	video := FindTemplate("study").Instructions(source.Video)
	for _, want := range []string{"YouTube 影片逐字稿", "修正同音錯字", "概括影片主題"} {
		if !strings.Contains(video, want) {
			t.Errorf("影片提示詞缺少 %q", want)
		}
	}
	web := FindTemplate("study").Instructions(source.Web)
	for _, want := range []string{"網頁文章內文", "只根據內文內容", "概括文章主題", "標籤："} {
		if !strings.Contains(web, want) {
			t.Errorf("網頁提示詞缺少 %q", want)
		}
	}
	if strings.Contains(web, "同音錯字") || strings.Contains(web, "逐字稿") {
		t.Errorf("文字來源不應提到逐字稿或同音錯字：\n%s", web)
	}
}

func TestHeaderByKind(t *testing.T) {
	if h := (Meta{Title: "標題", Channel: "頻道"}).header(); h != "影片標題：標題\n頻道：頻道\n" {
		t.Errorf("影片 header 不應改變：%q", h)
	}
	if h := (Meta{Kind: source.Web, Title: "文章", Channel: "作者", Site: "網站"}).header(); h != "文章標題：文章\n作者：作者\n網站：網站\n" {
		t.Errorf("網頁 header 不對：%q", h)
	}
	if h := (Meta{Kind: source.PDF, Title: "文件", Pages: 12}).header(); h != "文件標題：文件\n頁數：12\n" {
		t.Errorf("PDF header 不對：%q", h)
	}
}

func TestPDFCitesPages(t *testing.T) {
	s := FindTemplate("study").Instructions(source.PDF)
	if !strings.Contains(s, "（p.N）") || !strings.Contains(s, "PDF 文件內文") {
		t.Fatalf("PDF 提示詞應要求標頁碼：\n%s", s)
	}
	if strings.Contains(FindTemplate("study").Instructions(source.Web), "p.N") {
		t.Fatal("網頁不應要求標頁碼")
	}
}
