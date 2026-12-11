package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/text/encoding/traditionalchinese"
)

func article(extraHead string) string {
	p := strings.Repeat("番茄工作法是一種時間管理方法，每工作二十五分鐘就休息五分鐘，重複四次後休息比較久。", 4)
	return `<!doctype html><html><head><title>番茄工作法完整介紹 | 範例網站</title>
<meta property="og:site_name" content="範例網站">` + extraHead + `
<script>var tracking = 1;</script></head><body>
<nav><a href="/">首頁</a> <a href="/about">關於</a></nav>
<article><h1>番茄工作法完整介紹</h1><p class="byline">作者：王小明</p>
<p>` + p + `</p><h2>步驟</h2><ul><li>設定計時器</li><li>專心工作</li></ul>
<p><img src="/a.png" alt="示意圖"> ` + p + `</p>
<table><thead><tr><th>階段</th><th>時間</th></tr></thead><tbody><tr><td>工作</td><td>25 分鐘</td></tr></tbody></table>
<p>` + p + ` <a href="/more">延伸閱讀</a></p></article>
<footer>版權所有</footer></body></html>`
}

func serve(t *testing.T, h http.HandlerFunc) string {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestFetchAndExtract(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("應該送出 User-Agent")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(article("")))
	})
	page, err := Fetch(context.Background(), url+"/post")
	if err != nil {
		t.Fatal(err)
	}
	a, err := Extract(page)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.Title, "番茄工作法完整介紹") || a.SiteName != "範例網站" || a.IsMedia {
		t.Fatalf("資訊不對：%+v", a)
	}
	for _, want := range []string{"## 步驟", "- 設定計時器", "| 階段 | 時間", "[延伸閱讀](" + url + "/more)"} {
		if !strings.Contains(a.Markdown, want) {
			t.Errorf("內文缺少 %q：\n%s", want, a.Markdown)
		}
	}
	for _, bad := range []string{"a.png", "tracking", "版權所有", "關於"} {
		if strings.Contains(a.Markdown, bad) {
			t.Errorf("內文不應有 %q：\n%s", bad, a.Markdown)
		}
	}
}

func TestFetchBig5(t *testing.T) {
	big5, err := traditionalchinese.Big5.NewEncoder().String(article(""))
	if err != nil {
		t.Fatal(err)
	}
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=big5")
		_, _ = w.Write([]byte(big5))
	})
	page, err := Fetch(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	a, err := Extract(page)
	if err != nil || !strings.Contains(a.Markdown, "每工作二十五分鐘") {
		t.Fatalf("Big5 沒有轉成 UTF-8：%v\n%s", err, a.Markdown)
	}
}

func TestFetchErrors(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF-1.7 ..."))
		case "/zip":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write([]byte("PK"))
		default:
			http.Error(w, "no", http.StatusForbidden)
		}
	})
	if _, err := Fetch(context.Background(), url+"/pdf"); !errors.Is(err, ErrPDF) {
		t.Errorf("PDF 應回傳 ErrPDF：%v", err)
	}
	if _, err := Fetch(context.Background(), url+"/zip"); err == nil || !strings.Contains(err.Error(), "不是網頁") {
		t.Errorf("zip 應回傳不是網頁：%v", err)
	}
	if _, err := Fetch(context.Background(), url+"/x"); err == nil || !strings.Contains(err.Error(), "登入") {
		t.Errorf("403 應提示可能需要登入：%v", err)
	}
}

func TestExtractMediaPage(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(article(`<meta property="og:type" content="video.other">`)))
	})
	page, err := Fetch(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := Extract(page); !a.IsMedia {
		t.Fatal("og:type video 應標示為影音頁")
	}
}

func TestFetchPDFByURLSuffix(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("%PDF-1.4 data"))
	})
	page, err := Fetch(context.Background(), url+"/a.pdf")
	if !errors.Is(err, ErrPDF) || string(page.HTML) != "%PDF-1.4 data" {
		t.Fatalf("octet-stream 的 PDF 也應辨認出來：%v", err)
	}
}
