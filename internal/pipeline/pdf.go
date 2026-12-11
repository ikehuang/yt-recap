package pipeline

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"yt-recap/internal/config"
	"yt-recap/internal/source"
	"yt-recap/internal/tools"
)

// minRunesPerPage 是平均每頁少於這個字數（不含空白）就當成掃描版 PDF。
const minRunesPerPage = 50

// errNeedPoppler 是沒有安裝 pdftotext 時的錯誤。
var errNeedPoppler = errors.New("找不到 pdftotext（poppler），請到「環境檢查」安裝這個選用工具")

// acquirePDF 處理本機 PDF：讀取檔案資訊 → 擷取文字。
func acquirePDF(ctx context.Context, path string, s config.Settings, r Reporter, run runFunc) (Content, error) {
	r.Step(StepRead, "running", "")
	path = expandHome(path)
	st, err := os.Stat(path)
	if err == nil && st.IsDir() {
		err = fmt.Errorf("這是資料夾，不是檔案：%s", path)
	} else if err != nil {
		err = fmt.Errorf("找不到檔案：%s", path)
	}
	if err != nil {
		r.Step(StepRead, "error", err.Error())
		return Content{}, err
	}
	work, err := newWork(s, mediaID(path, st))
	if err != nil {
		return Content{}, err
	}
	return pdfContentFrom(ctx, path, path, work, s, r, run)
}

// pdfContentFrom 讀 PDF 資訊並擷取文字。src 是寫進筆記的來源（本機路徑或原始網址）。
func pdfContentFrom(ctx context.Context, path, src, work string, s config.Settings, r Reporter, run runFunc) (Content, error) {
	pdftotext := tools.Find("pdftotext", s.ToolPaths["pdftotext"])
	if pdftotext == "" {
		r.Step(StepRead, "error", errNeedPoppler.Error())
		return Content{}, errNeedPoppler
	}
	name := trimPDFExt(filepath.Base(path))
	if src != path { // 網址：用網址最後一段當備用標題
		name = trimPDFExt(urlBase(src))
	}
	info := pdfInfo{}
	if pdfinfo := tools.Find("pdfinfo", s.ToolPaths["pdfinfo"]); pdfinfo != "" {
		res, err := run(pdfinfo, []string{"-enc", "UTF-8", path}, nil)
		if err != nil {
			if ctx.Err() != nil {
				return Content{}, ctx.Err()
			}
			err = pdfError(err, res.Stdout+res.Stderr)
			r.Step(StepRead, "error", err.Error())
			return Content{}, err
		}
		info = parsePDFInfo(res.Stdout)
	}
	title := pdfTitle(info.Title, name)
	r.Step(StepRead, "done", fmt.Sprintf("%s｜%d 頁", title, info.Pages))

	r.Step(StepExtract, "running", "")
	out := filepath.Join(work, "pdf.txt")
	if res, err := run(pdftotext, []string{"-enc", "UTF-8", path, out}, nil); err != nil {
		if ctx.Err() != nil {
			return Content{}, ctx.Err()
		}
		err = pdfError(err, res.Stdout+res.Stderr)
		r.Step(StepExtract, "error", err.Error())
		return Content{}, err
	}
	b, err := os.ReadFile(out)
	if err != nil {
		r.Step(StepExtract, "error", err.Error())
		return Content{}, err
	}
	text, pages, chars := formatPDFText(string(b))
	if info.Pages == 0 {
		info.Pages = pages
	}
	if chars == 0 || chars/max(1, info.Pages) < minRunesPerPage {
		err := fmt.Errorf("這份 PDF 幾乎沒有文字（%d 頁、%d 字），看起來是掃描版或圖片，目前不支援文字辨識（OCR）", info.Pages, chars)
		r.Step(StepExtract, "error", err.Error())
		return Content{}, err
	}
	r.Step(StepExtract, "done", fmt.Sprintf("%s｜%d 頁｜%d 字", title, info.Pages, chars))

	c := pdfContent(src, title, info.Author, info.Pages, text)
	c.work = work
	return c, nil
}

func pdfContent(src, title, author string, pages int, text string) Content {
	return Content{
		Kind: source.PDF, Title: title, Author: author, Pages: pages, Site: string(source.PDF),
		Source: src, Text: text, TextSource: "PDF 文字",
	}
}

type pdfInfo struct {
	Title, Author string
	Pages         int
}

// parsePDFInfo 解析 pdfinfo 的「Key: value」輸出。
func parsePDFInfo(out string) pdfInfo {
	var info pdfInfo
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "Title":
			info.Title = v
		case "Author":
			info.Author = v
		case "Pages":
			info.Pages, _ = strconv.Atoi(v)
		}
	}
	return info
}

var (
	officePrefix = regexp.MustCompile(`(?i)^microsoft (word|powerpoint|excel) - `)
	docExt       = regexp.MustCompile(`(?i)\.(docx?|pptx?|xlsx?|pdf|txt|rtf|pages|key)$`)
)

// pdfTitle 用 PDF 內建標題，但很多 PDF 的標題是「Microsoft Word - 檔名.docx」「untitled」這類沒意義的值，這時改用檔名。
func pdfTitle(meta, fallback string) string {
	t := strings.TrimSpace(officePrefix.ReplaceAllString(meta, ""))
	lower := strings.ToLower(t)
	switch {
	case t == "", lower == "untitled", lower == "title", strings.HasPrefix(lower, "untitled"),
		docExt.MatchString(t):
		if fallback != "" {
			return fallback
		}
	}
	if t == "" {
		return "PDF 文件"
	}
	return t
}

var manyBlank = regexp.MustCompile(`\n{3,}`)

// formatPDFText 把 pdftotext 的輸出整理成每頁開頭有「【第 N 頁】」的文字，回傳文字、頁數與字數（不含空白）。
// pdftotext 用換頁字元 \f 分隔每一頁；空白頁不輸出標記，但頁碼照算。
func formatPDFText(raw string) (string, int, int) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	pages := strings.Split(strings.TrimRight(raw, "\f\n "), "\f")
	var b strings.Builder
	chars := 0
	for i, p := range pages {
		lines := strings.Split(p, "\n")
		for j, l := range lines {
			lines[j] = strings.TrimRightFunc(l, unicode.IsSpace)
		}
		p = strings.TrimSpace(manyBlank.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
		if p == "" {
			continue
		}
		for _, r := range p {
			if !unicode.IsSpace(r) {
				chars++
			}
		}
		fmt.Fprintf(&b, "【第 %d 頁】\n%s\n\n", i+1, p)
	}
	return strings.TrimSpace(b.String()), len(pages), chars
}

// pdfError 把 poppler 的錯誤轉成看得懂的說明。
func pdfError(err error, out string) error {
	lower := strings.ToLower(out + " " + err.Error())
	switch {
	case strings.Contains(lower, "password"):
		return errors.New("這份 PDF 有密碼保護，請先用其他工具移除密碼再處理")
	case strings.Contains(lower, "may not be a pdf") || strings.Contains(lower, "couldn't find trailer") || strings.Contains(lower, "syntax error"):
		return fmt.Errorf("檔案可能損壞或不是 PDF：%w", err)
	}
	return err
}

// trimPDFExt 只去掉 .pdf 副檔名：arXiv 這類網址的最後一段是「1706.03762」，不能把「.03762」當副檔名拿掉。
func trimPDFExt(name string) string {
	if strings.EqualFold(filepath.Ext(name), ".pdf") {
		return name[:len(name)-4]
	}
	return name
}

// urlBase 回傳網址路徑的最後一段（去掉查詢字串）。
func urlBase(u string) string {
	u, _, _ = strings.Cut(u, "?")
	u, _, _ = strings.Cut(u, "#")
	b := path.Base(strings.TrimRight(u, "/"))
	if s, err := url.PathUnescape(b); err == nil {
		b = s
	}
	return b
}
