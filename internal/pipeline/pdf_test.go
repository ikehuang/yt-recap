package pipeline

import (
	"errors"
	"strings"
	"testing"
	"time"

	"yt-recap/internal/ai"
	"yt-recap/internal/source"
)

func TestFormatPDFText(t *testing.T) {
	raw := "第一頁標題   \n\n\n\n內容一\f\f第三頁   內容\r\n第二行\f"
	text, pages, chars := formatPDFText(raw)
	want := "【第 1 頁】\n第一頁標題\n\n內容一\n\n【第 3 頁】\n第三頁   內容\n第二行"
	if text != want || pages != 3 {
		t.Fatalf("got %q pages=%d", text, pages)
	}
	if chars != len([]rune("第一頁標題內容一第三頁內容第二行")) {
		t.Fatalf("chars = %d", chars)
	}
	if _, _, c := formatPDFText("\f\f  \f"); c != 0 {
		t.Fatalf("空白 PDF 字數應為 0：%d", c)
	}
}

func TestParsePDFInfo(t *testing.T) {
	out := "Title:           Microsoft Word - 報告.docx\nAuthor:          王小明\nCreator:         Word\nPages:           12\nEncrypted:       no\n"
	info := parsePDFInfo(out)
	if info.Title != "Microsoft Word - 報告.docx" || info.Author != "王小明" || info.Pages != 12 {
		t.Fatalf("%+v", info)
	}
}

func TestPDFTitle(t *testing.T) {
	cases := []struct{ meta, fallback, want string }{
		{"機器學習導論", "file", "機器學習導論"},
		{"Microsoft Word - 期末報告.docx", "期末報告", "期末報告"},
		{"Microsoft PowerPoint - 簡報", "x", "簡報"},
		{"untitled", "講義", "講義"},
		{"", "講義", "講義"},
		{"", "", "PDF 文件"},
	}
	for _, c := range cases {
		if got := pdfTitle(c.meta, c.fallback); got != c.want {
			t.Errorf("pdfTitle(%q, %q) = %q，想要 %q", c.meta, c.fallback, got, c.want)
		}
	}
}

func TestPDFErrorAndURLBase(t *testing.T) {
	if err := pdfError(errors.New("exit status 1"), "Command Line Error: Incorrect password"); !strings.Contains(err.Error(), "密碼") {
		t.Fatal(err)
	}
	if got := urlBase("https://example.com/files/%E8%AC%9B%E7%BE%A9.pdf?dl=1#p2"); got != "講義.pdf" {
		t.Fatal(got)
	}
	if got := trimPDFExt(urlBase("https://arxiv.org/pdf/1706.03762")); got != "1706.03762" {
		t.Fatal(got)
	}
	if got := trimPDFExt("講義.PDF"); got != "講義" {
		t.Fatal(got)
	}
}

func TestBuildDocPDF(t *testing.T) {
	c := pdfContent("/Users/me/講義.pdf", "講義", "王老師", 12, "【第 1 頁】\n內文")
	doc, _ := buildDoc(c, "Claude", "學習筆記", "# 重點（p.1）\n標籤：#學習", true, time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), ai.Library{})
	for _, want := range []string{"type: pdf\n", "author: \"王老師\"\npages: 12\n", "  - \"pdf\"\n",
		"> 作者：王老師｜頁數：12｜內文：PDF 文字｜摘要：Claude"} {
		if !strings.Contains(doc, want) {
			t.Fatalf("缺少 %q：\n%s", want, doc)
		}
	}
	if got := strings.Join(StepsFor(source.PDF), ","); got != "read,extract,summarize,save" {
		t.Fatal(got)
	}
}
