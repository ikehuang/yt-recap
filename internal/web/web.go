// Package web 下載網頁並擷取文章內文，轉成保留標題、清單、表格的 Markdown。
// 只處理伺服器直接回傳的 HTML：需要登入、付費牆或由 JavaScript 載入的內容抓不到。
package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"codeberg.org/readeck/go-readability/v2"
	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
)

// MaxBytes 是網頁大小上限；PDF 的上限是 MaxPDFBytes。
const (
	MaxBytes    = 10 << 20
	MaxPDFBytes = 100 << 20
)

// ErrPDF 表示網址回傳的是 PDF，不是網頁。
var ErrPDF = errors.New("網址回傳的是 PDF")

// Client 是下載用的 HTTP client；測試時可替換。
var Client = &http.Client{Timeout: 30 * time.Second}

// userAgent 用一般瀏覽器的字串：不少網站會擋掉看起來像程式的請求。
const userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"

// Page 是下載回來的網頁（已轉成 UTF-8）。
type Page struct {
	URL  *url.URL // 轉址後的最終網址
	HTML []byte
}

// Fetch 下載網頁。PDF 回傳 ErrPDF（Page.HTML 是 PDF 內容）；其他非 HTML 內容回傳錯誤。
func Fetch(ctx context.Context, rawURL string) (Page, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Page{}, fmt.Errorf("網址格式不對：%w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/pdf;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-TW,zh;q=0.9,en;q=0.8")
	resp, err := Client.Do(req)
	if err != nil {
		return Page{}, fmt.Errorf("無法連線：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		hint := ""
		switch resp.StatusCode {
		case 401, 402, 403:
			hint = "（可能需要登入、有付費牆，或網站不允許程式讀取）"
		case 404, 410:
			hint = "（網頁不存在）"
		}
		return Page{}, fmt.Errorf("網站回應 %s%s", resp.Status, hint)
	}
	ct := resp.Header.Get("Content-Type")
	mt, _, _ := mime.ParseMediaType(ct)
	// 可能是 PDF 時（Content-Type 或網址看起來是）放寬大小上限
	limit := MaxBytes
	if mt == "application/pdf" || mt == "application/octet-stream" ||
		strings.HasSuffix(strings.ToLower(resp.Request.URL.Path), ".pdf") {
		limit = MaxPDFBytes
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return Page{}, fmt.Errorf("下載中斷：%w", err)
	}
	if len(body) > limit {
		return Page{}, fmt.Errorf("檔案超過 %d MB，不處理", limit>>20)
	}
	if mt == "application/pdf" || bytes.HasPrefix(body, []byte("%PDF-")) {
		return Page{URL: resp.Request.URL, HTML: body}, ErrPDF
	}
	if len(body) > MaxBytes {
		return Page{}, fmt.Errorf("網頁超過 %d MB，不處理", MaxBytes>>20)
	}
	if mt != "" && mt != "text/html" && mt != "application/xhtml+xml" && mt != "text/plain" {
		return Page{}, fmt.Errorf("這個網址不是網頁（%s）", mt)
	}
	// 依 Content-Type 或 <meta charset> 轉成 UTF-8（台灣有些舊網站是 Big5）
	r, err := charset.NewReader(bytes.NewReader(body), ct)
	if err == nil {
		if b, err := io.ReadAll(r); err == nil {
			body = b
		}
	}
	return Page{URL: resp.Request.URL, HTML: body}, nil
}

// Article 是擷取出來的文章。
type Article struct {
	Title    string
	Byline   string // 作者
	SiteName string
	Markdown string // 內文
	// IsMedia 表示網頁自稱是影音頁（og:type 是 video.* 或 music.*），內文多半只是說明。
	IsMedia bool
}

// dropTags 是擷取內文時移除的元素：圖片與嵌入內容對摘要沒有幫助，只會佔掉提示詞長度。
var dropTags = map[atom.Atom]bool{
	atom.Img: true, atom.Picture: true, atom.Svg: true, atom.Video: true, atom.Audio: true,
	atom.Iframe: true, atom.Script: true, atom.Style: true, atom.Noscript: true,
	atom.Button: true, atom.Form: true, atom.Input: true, atom.Select: true,
}

var blankLines = regexp.MustCompile(`\n{3,}`)

// Extract 從 HTML 取出文章標題、作者、網站名稱與 Markdown 內文。
func Extract(page Page) (Article, error) {
	doc, err := html.Parse(bytes.NewReader(page.HTML))
	if err != nil {
		return Article{}, fmt.Errorf("無法解析網頁：%w", err)
	}
	ogType := strings.ToLower(metaContent(doc, "og:type"))
	a := Article{IsMedia: strings.HasPrefix(ogType, "video") || strings.HasPrefix(ogType, "music")}

	art, err := readability.FromDocument(doc, page.URL)
	if err != nil {
		return a, fmt.Errorf("抓不到內文：%w", err)
	}
	a.Title = clean(art.Title())
	a.Byline = clean(art.Byline())
	a.SiteName = clean(art.SiteName())
	if a.SiteName == "" && page.URL != nil {
		a.SiteName = strings.TrimPrefix(page.URL.Hostname(), "www.")
	}
	if art.Node == nil {
		return a, nil
	}
	removeNodes(art.Node)

	conv := converter.NewConverter(converter.WithPlugins(
		base.NewBasePlugin(), commonmark.NewCommonmarkPlugin(), table.NewTablePlugin(),
	))
	var opts []converter.ConvertOptionFunc
	if page.URL != nil {
		opts = append(opts, converter.WithDomain(page.URL.Scheme+"://"+page.URL.Host))
	}
	md, err := conv.ConvertNode(art.Node, opts...)
	if err != nil {
		return a, fmt.Errorf("內文轉換失敗：%w", err)
	}
	a.Markdown = strings.TrimSpace(blankLines.ReplaceAllString(string(md), "\n\n"))
	return a, nil
}

func removeNodes(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && dropTags[c.DataAtom] {
			n.RemoveChild(c)
		} else {
			removeNodes(c)
		}
		c = next
	}
}

// metaContent 回傳 <meta property|name="key" content="..."> 的 content。
func metaContent(n *html.Node, key string) string {
	if n.Type == html.ElementNode && n.DataAtom == atom.Meta {
		var k, v string
		for _, at := range n.Attr {
			switch strings.ToLower(at.Key) {
			case "property", "name":
				k = strings.ToLower(at.Val)
			case "content":
				v = at.Val
			}
		}
		if k == key {
			return v
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if v := metaContent(c, key); v != "" {
			return v
		}
	}
	return ""
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }
