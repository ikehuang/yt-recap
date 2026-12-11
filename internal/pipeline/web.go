package pipeline

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"yt-recap/internal/config"
	"yt-recap/internal/source"
	"yt-recap/internal/web"
)

// minArticleRunes 是內文少於這個字數就當成「抓不到內文」。
const minArticleRunes = 200

// acquireWeb 下載網頁並擷取內文。內文太少或網頁自稱是影音頁時，改試 yt-dlp（可能是 Podcast、影片頁）。
func acquireWeb(ctx context.Context, url string, s config.Settings, r Reporter, run runFunc) (Content, error) {
	r.Step(StepFetch, "running", "")
	page, err := web.Fetch(ctx, url)
	if errors.Is(err, web.ErrPDF) {
		return pdfFromURL(ctx, url, page.HTML, s, r, run)
	}
	if err != nil {
		if ctx.Err() != nil {
			return Content{}, ctx.Err()
		}
		r.Step(StepFetch, "error", err.Error())
		return Content{}, err
	}
	fetched := fmt.Sprintf("%d KB", (len(page.HTML)+1023)/1024)
	r.Step(StepFetch, "done", fetched)
	// backToWeb 從 yt-dlp 的步驟清單換回網頁的步驟清單（換清單會清掉不在新清單裡的狀態）
	backToWeb := func() {
		r.Steps(StepsFor(source.Web))
		r.Step(StepFetch, "done", fetched)
	}

	r.Step(StepExtract, "running", "")
	art, err := web.Extract(page)
	thin := err != nil || len([]rune(art.Markdown)) < minArticleRunes

	if thin || art.IsMedia {
		why := "內文太少"
		if !thin {
			why = "這是影音頁"
		}
		r.Log(why + "，改用影片方式（yt-dlp）處理…")
		r.Steps(StepsFor(source.Video))
		c, verr := acquireVideo(ctx, url, s, r, run)
		if verr == nil || ctx.Err() != nil {
			return c, verr
		}
		backToWeb()
		if thin {
			msg := "抓不到網頁內文，可能需要登入、有付費牆，或內容由 JavaScript 載入"
			if err != nil {
				msg += "（" + err.Error() + "）"
			}
			r.Step(StepExtract, "error", msg)
			return Content{}, errors.New(msg)
		}
		// 影音頁但 yt-dlp 不支援：退回整理網頁上的文字
		r.Log("yt-dlp 無法處理，改整理網頁上的文字")
	}

	title := art.Title
	if title == "" {
		title = art.SiteName
	}
	r.Step(StepExtract, "done", fmt.Sprintf("%s｜%s｜%d 字", title, art.SiteName, len([]rune(art.Markdown))))

	work, err := newWork(s, webID(url))
	if err != nil {
		return Content{}, err
	}
	c := webContent(url, art)
	c.Title = title
	c.work = work
	return c, nil
}

// pdfFromURL 把網址下載到的 PDF 存進暫存資料夾，再照本機 PDF 處理；筆記來源寫原始網址。
func pdfFromURL(ctx context.Context, url string, data []byte, s config.Settings, r Reporter, run runFunc) (Content, error) {
	fetched := fmt.Sprintf("PDF，%d KB", (len(data)+1023)/1024)
	r.Steps(append([]string{StepFetch}, StepsFor(source.PDF)...))
	r.Step(StepFetch, "done", fetched)
	work, err := newWork(s, webID(url))
	if err != nil {
		return Content{}, err
	}
	path := filepath.Join(work, "document.pdf")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return Content{}, err
	}
	return pdfContentFrom(ctx, path, url, work, s, r, run)
}

func webContent(url string, art web.Article) Content {
	return Content{
		Kind: source.Web, Title: art.Title, Author: art.Byline, SiteName: art.SiteName,
		Site: string(source.Web), Source: url, Text: art.Markdown, TextSource: "網頁內文",
	}
}

// webID 是網頁的暫存資料夾名稱。
func webID(url string) string {
	h := sha1.Sum([]byte(url))
	return "web-" + hex.EncodeToString(h[:6])
}
