// Package pipeline 是每個項目的處理流程：先依來源取得文字，再由 AI 整理成本機 .md。
// 影片：影片資訊 → 字幕 / 下載音訊 → 16 kHz WAV → Whisper → AI 摘要 → 存檔。
package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"yt-recap/internal/ai"
	"yt-recap/internal/config"
	"yt-recap/internal/fsutil"
	"yt-recap/internal/procs"
	"yt-recap/internal/source"
	"yt-recap/internal/tools"
	"yt-recap/internal/vtt"
)

// 步驟代號，前端用來更新狀態。
const (
	StepInfo       = "info"
	StepSubtitles  = "subtitles"
	StepDownload   = "download"
	StepConvert    = "convert"
	StepTranscribe = "transcribe"
	StepSummarize  = "summarize"
	StepSave       = "save"
	StepRead       = "read"    // 本機檔案：讀取檔案資訊
	StepFetch      = "fetch"   // 網頁：下載
	StepExtract    = "extract" // 網頁：擷取內文
)

// Reporter 把進度送到介面。
type Reporter interface {
	Step(step, status, detail string) // status: running / done / skipped / error
	Progress(pct float64, label string)
	Log(line string)
	SummaryChunk(text string)
	Steps(ids []string) // 這個項目會經過的步驟（依來源不同）
}

// Result 是一支影片的處理結果。
type Result struct {
	Title    string `json:"title"`
	Path     string `json:"path"`
	Source   string `json:"source"`
	Provider string `json:"provider"`
}

type videoInfo struct {
	ID, Title, Channel string
	Extractor          string // yt-dlp 的 extractor_key，例如 Youtube、Facebook
	Description        string // 影片說明／貼文內文
	Duration           float64
}

// isYouTube 判斷是不是 YouTube 影片（封面與字幕來源的文字依此決定）。
func (v videoInfo) isYouTube() bool {
	return v.Extractor == "" || strings.HasPrefix(v.Extractor, "Youtube")
}

// Content 是任何來源整理前的共同格式。
type Content struct {
	Kind        source.Kind
	ID          string // 暫存資料夾名稱
	Title       string
	Author      string  // 頻道／作者
	Site        string  // 固定標籤用的網站名稱：youtube、facebook…（小寫）
	SiteName    string  // 網頁的網站名稱（顯示用）
	Source      string  // 原始網址或檔案路徑
	Duration    float64 // 影音才有
	Pages       int     // PDF 才有
	Description string  // 只用來核對專有名詞拼法
	Text        string  // 逐字稿或內文
	TextSource  string  // 「YouTube 字幕」「Whisper」「網頁內文」「PDF 文字」
	VideoID     string  // YouTube 影片 ID（封面用）
	work        string  // 暫存資料夾路徑
}

// StepsFor 回傳某種來源會經過的步驟，前端依此畫出步驟清單。
func StepsFor(k source.Kind) []string {
	switch k {
	case source.Web:
		return []string{StepFetch, StepExtract, StepSummarize, StepSave}
	case source.PDF:
		return []string{StepRead, StepExtract, StepSummarize, StepSave}
	case source.Media:
		return []string{StepRead, StepConvert, StepTranscribe, StepSummarize, StepSave}
	default:
		return []string{StepInfo, StepSubtitles, StepDownload, StepConvert, StepTranscribe, StepSummarize, StepSave}
	}
}

// Run 處理一個網址或檔案：先依來源取得文字，再交給 AI 整理並存檔。
func Run(ctx context.Context, input string, s config.Settings, r Reporter) (*Result, error) {
	provider, ok := s.FindProvider(s.Provider)
	if !ok {
		return nil, fmt.Errorf("未知的 AI 供應商：%s", s.Provider)
	}
	input = source.Clean(input)
	kind := source.Detect(input)
	if kind == source.Unsupported {
		r.Steps([]string{}) // 沒有要跑的步驟，畫面只顯示錯誤
		return nil, fmt.Errorf("不支援這種檔案：%s\n（目前支援的本機檔案：%s）", filepath.Base(input), strings.Join(source.FileExts(), " "))
	}
	r.Steps(StepsFor(kind))
	env := tools.Env()
	run := func(bin string, args []string, onLine func(string, string)) (procs.Result, error) {
		r.Log("$ " + filepath.Base(bin) + " " + strings.Join(args, " "))
		return procs.Run(ctx, bin, args, procs.Options{Env: env, OnLine: onLine})
	}

	var c Content
	var err error
	switch kind {
	case source.Media:
		c, err = acquireMedia(ctx, input, s, r, run)
	case source.Web:
		c, err = acquireWeb(ctx, input, s, r, run)
	case source.PDF:
		c, err = acquirePDF(ctx, input, s, r, run)
	default:
		c, err = acquireVideo(ctx, input, s, r, run)
	}
	if err != nil {
		return nil, err
	}
	return finish(ctx, c, s, provider, r)
}

// newWork 建立暫存資料夾 <輸出資料夾>/.work/<id>。
func newWork(s config.Settings, id string) (string, error) {
	work := filepath.Join(s.OutputDir, ".work", id)
	return work, os.MkdirAll(work, 0o755)
}

// acquireVideo 用 yt-dlp 取得影片資訊，優先用現成字幕，沒有就下載音訊給 Whisper 轉錄。
func acquireVideo(ctx context.Context, url string, s config.Settings, r Reporter, run runFunc) (Content, error) {
	ytdlp := tools.Find("yt-dlp", s.ToolPaths["yt-dlp"])
	if ytdlp == "" {
		return Content{}, errors.New("找不到 yt-dlp，請先到「環境檢查」安裝")
	}
	ytArgs := func(extra ...string) []string {
		return append([]string{"--no-playlist", "--no-warnings", "--encoding", "utf-8"}, extra...)
	}

	// 1. 影片資訊
	r.Step(StepInfo, "running", "")
	res, err := run(ytdlp, ytArgs("--skip-download",
		"--print", "id", "--print", "title", "--print", "duration",
		"--print", "%(channel,uploader|)s", "--print", "extractor_key",
		"--print", "%(description)j", url), nil)
	if err != nil {
		if ctx.Err() == nil {
			err = fmt.Errorf("%w\n（如果是網站改版造成，請到「環境檢查」按 yt-dlp 的「更新」；"+
				"Facebook 私人或社團影片需要登入，目前不支援）", err)
		}
		r.Step(StepInfo, "error", err.Error())
		return Content{}, err
	}
	info, err := parseInfo(res.Stdout)
	if err != nil {
		r.Step(StepInfo, "error", err.Error())
		return Content{}, err
	}
	r.Step(StepInfo, "done", fmt.Sprintf("%s｜%s｜%s", info.Title, info.Channel, fmtDuration(info.Duration)))

	work, err := newWork(s, info.ID)
	if err != nil {
		return Content{}, err
	}

	// 2. 現成字幕
	var transcript, textSource string
	if s.UseSubtitles {
		r.Step(StepSubtitles, "running", "")
		_, err := run(ytdlp, ytArgs("--skip-download", "--write-subs",
			"--sub-langs", "zh-Hant.*,zh-TW,zh-HK,zh.*,zh-Hans.*,en.*",
			"--sub-format", "vtt", "-o", filepath.Join(work, "sub"), url), nil)
		if err == nil {
			if text := readSubs(work); text != "" {
				transcript, textSource = text, info.siteName()+" 字幕"
			}
		}
		if ctx.Err() != nil {
			return Content{}, ctx.Err()
		}
		if transcript != "" {
			r.Step(StepSubtitles, "done", fmt.Sprintf("找到字幕，%d 字", len([]rune(transcript))))
		} else {
			r.Step(StepSubtitles, "skipped", "沒有人工字幕，改用 Whisper")
		}
	} else {
		r.Step(StepSubtitles, "skipped", "已關閉")
	}

	if transcript == "" {
		transcript, err = transcribe(ytdlp, ytArgs, url, work, s, r, run)
		if err != nil {
			return Content{}, err
		}
		textSource = "Whisper"
	} else {
		for _, st := range []string{StepDownload, StepConvert, StepTranscribe} {
			r.Step(st, "skipped", "使用字幕")
		}
	}

	c := info.content(url, textSource, transcript)
	c.work = work
	return c, nil
}

// finish 是所有來源共用的後半段：AI 摘要 → 組出筆記 → 存檔 → 清掉暫存檔。
func finish(ctx context.Context, c Content, s config.Settings, provider ai.Provider, r Reporter) (*Result, error) {
	// 先把逐字稿／內文存起來，摘要失敗時之後可以重試
	_ = os.WriteFile(filepath.Join(c.work, "transcript.txt"), []byte(c.Text), 0o644)

	r.Step(StepSummarize, "running", provider.Name)
	r.Progress(-1, "AI 整理中…")
	aiDir := filepath.Join(c.work, "ai") // 空資料夾，避免 CLI 讀到其他檔案
	tmpl := ai.FindTemplate(s.Template)
	// 輸出資料夾既有的標籤與筆記：讓 AI 沿用標籤、挑相關筆記做雙向連結
	meta := ai.Meta{
		Kind: c.Kind, Title: c.Title, Channel: c.Author, Site: c.SiteName, Pages: c.Pages,
		Description: c.Description, Library: ai.LoadLibrary(s.OutputDir),
	}
	summary, err := ai.Summarize(ctx, provider, tmpl, meta,
		c.Text, aiDir, r.SummaryChunk, func(msg string) { r.Step(StepSummarize, "running", msg) })
	if err != nil {
		r.Step(StepSummarize, "error", err.Error())
		return nil, fmt.Errorf("AI 摘要失敗（%s保留在 %s）：%w", textNoun(c.Kind), c.work, err)
	}
	r.Step(StepSummarize, "done", "")

	r.Step(StepSave, "running", "")
	// 網頁與 PDF 不附原文（太長，也有著作權問題），只有影音可以附逐字稿
	withText := s.IncludeTranscript && c.Kind.Spoken()
	doc, name := buildDoc(c, provider.Name, tmpl.Name, summary, withText, time.Now(), meta.Library)
	path := uniquePath(filepath.Join(s.OutputDir, name+".md"))
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		r.Step(StepSave, "error", err.Error())
		return nil, err
	}
	r.Step(StepSave, "done", path)
	if !s.KeepAudio {
		_ = os.RemoveAll(c.work)
	}
	r.Progress(100, "完成")
	return &Result{Title: c.Title, Path: path, Source: c.TextSource, Provider: provider.Name}, nil
}

// textNoun 是錯誤訊息裡對文字的稱呼。
func textNoun(k source.Kind) string {
	if k.Spoken() {
		return "逐字稿"
	}
	return "內文"
}

type runFunc func(bin string, args []string, onLine func(string, string)) (procs.Result, error)

var (
	dlPct      = regexp.MustCompile(`\[download\]\s+([\d.]+)%`)
	whisperPct = regexp.MustCompile(`progress\s*=\s*(\d+)%`)
)

// 步驟 3–5：下載音訊 → 轉 WAV → Whisper
func transcribe(ytdlp string, ytArgs func(...string) []string, url, work string,
	s config.Settings, r Reporter, run runFunc) (string, error) {

	wt, err := findWhisperTools(s)
	if err != nil {
		return "", err
	}

	// 3. 下載音訊
	r.Step(StepDownload, "running", "")
	_, err = run(ytdlp, ytArgs("--newline", "-f", "bestaudio",
		"-o", filepath.Join(work, "audio.%(ext)s"), url), func(_, line string) {
		if m := dlPct.FindStringSubmatch(line); m != nil {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil {
				r.Progress(v, "下載音訊")
			}
		}
	})
	if err != nil {
		r.Step(StepDownload, "error", err.Error())
		return "", err
	}
	audio := findAudio(work)
	if audio == "" {
		r.Step(StepDownload, "error", "找不到下載的音訊檔")
		return "", errors.New("找不到下載的音訊檔")
	}
	r.Step(StepDownload, "done", filepath.Base(audio))
	return transcribeAudio(audio, work, wt, s, r, run)
}

// whisperTools 是轉錄需要的工具與模型路徑。
type whisperTools struct{ ffmpeg, whisper, model string }

func findWhisperTools(s config.Settings) (whisperTools, error) {
	wt := whisperTools{
		ffmpeg:  tools.Find("ffmpeg", s.ToolPaths["ffmpeg"]),
		whisper: tools.Find("whisper-cli", s.ToolPaths["whisper-cli"]),
		model:   tools.PickModel(s.WhisperModel),
	}
	switch {
	case wt.ffmpeg == "":
		return wt, errors.New("找不到 ffmpeg，請先到「環境檢查」安裝")
	case wt.whisper == "":
		return wt, errors.New("找不到 whisper-cli，請先到「環境檢查」安裝")
	case wt.model == "":
		return wt, errors.New("沒有 Whisper 模型，請先到「環境檢查」下載")
	}
	return wt, nil
}

// 步驟 4–5：任何影音檔 → 16 kHz WAV → Whisper
func transcribeAudio(audio, work string, wt whisperTools, s config.Settings, r Reporter, run runFunc) (string, error) {
	ffmpeg, whisper, model := wt.ffmpeg, wt.whisper, wt.model
	// 4. 轉 16 kHz 單聲道 WAV
	r.Step(StepConvert, "running", "")
	wav := filepath.Join(work, "audio16k.wav")
	if _, err := run(ffmpeg, []string{"-nostdin", "-loglevel", "error", "-y",
		"-i", audio, "-vn", "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", wav}, nil); err != nil {
		r.Step(StepConvert, "error", err.Error())
		return "", err
	}
	r.Step(StepConvert, "done", "")

	// 5. Whisper
	r.Step(StepTranscribe, "running", filepath.Base(model))
	lang := s.Language
	if lang == "" {
		lang = "auto"
	}
	args := []string{"-m", model, "-l", lang, "-t", strconv.Itoa(Threads()),
		"-f", wav, "-otxt", "-of", filepath.Join(work, "transcript-whisper"), "-pp"}
	if lang == "zh" {
		args = append(args, "--prompt", "以下是繁體中文的內容。")
	}
	start := time.Now()
	if _, err := run(whisper, args, func(_, line string) {
		if m := whisperPct.FindStringSubmatch(line); m != nil {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil {
				r.Progress(v, "Whisper 轉錄")
			}
		}
	}); err != nil {
		r.Step(StepTranscribe, "error", err.Error())
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(work, "transcript-whisper.txt"))
	if err != nil {
		r.Step(StepTranscribe, "error", err.Error())
		return "", err
	}
	text := strings.TrimSpace(string(b))
	if text == "" {
		r.Step(StepTranscribe, "error", "轉錄結果是空的")
		return "", errors.New("Whisper 轉錄結果是空的")
	}
	r.Step(StepTranscribe, "done", fmt.Sprintf("%d 字，耗時 %s", len([]rune(text)), time.Since(start).Round(time.Second)))
	return text, nil
}

// Threads 依 CPU 核心數決定 Whisper 執行緒：floor(核心數 / 2)，限制在 4–8。
func Threads() int {
	n := runtime.NumCPU() / 2
	return max(4, min(8, n))
}

// parseInfo 解析 yt-dlp 依序印出的 id / title / duration / channel / extractor_key / description（JSON 字串）。
func parseInfo(out string) (videoInfo, error) {
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(out, "\r\n", "\n")), "\n")
	if len(lines) < 6 {
		return videoInfo{}, fmt.Errorf("無法解析影片資訊：%q", out)
	}
	n := len(lines)
	// 標題可能含換行（Facebook 用貼文內文當標題）：id 取第一行，其餘四項取最後四行
	d, _ := strconv.ParseFloat(strings.TrimSpace(lines[n-4]), 64)
	var desc *string // 沒有說明時 yt-dlp 印出 null
	_ = json.Unmarshal([]byte(strings.TrimSpace(lines[n-1])), &desc)
	info := videoInfo{
		ID:        strings.TrimSpace(lines[0]),
		Title:     strings.Join(strings.Fields(strings.Join(lines[1:n-4], " ")), " "),
		Duration:  d,
		Channel:   strings.TrimSpace(lines[n-3]),
		Extractor: strings.TrimSpace(lines[n-2]),
	}
	if desc != nil {
		info.Description = strings.TrimSpace(*desc)
	}
	if info.Channel == "NA" {
		info.Channel = ""
	}
	if !info.isYouTube() {
		info.Title = cleanTitle(info.Title, info.Channel)
	}
	if info.Title == "" {
		info.Title = info.ID
	}
	return info, nil
}

// content 把 yt-dlp 的影片資訊轉成共同格式。
func (v videoInfo) content(url, textSource, transcript string) Content {
	c := Content{
		Kind: source.Video, ID: v.ID, Title: v.Title, Author: v.Channel,
		Site: v.siteTag(), Source: url, Duration: v.Duration,
		Text: transcript, TextSource: textSource,
	}
	if v.isYouTube() {
		c.VideoID = v.ID
	} else {
		// Facebook 等網站的貼文內文常寫有正確的專案名稱與網址，讓 AI 修正 Whisper 聽錯的專有名詞。
		// YouTube 說明多半是贊助與連結，先不加。
		c.Description = v.Description
	}
	return c
}

// siteTag 是筆記固定標籤用的網站名稱（小寫）。
func (v videoInfo) siteTag() string {
	if v.isYouTube() {
		return "youtube"
	}
	return strings.ToLower(v.Extractor)
}

// siteName 是筆記裡顯示的網站名稱。
func (v videoInfo) siteName() string {
	if v.isYouTube() {
		return "YouTube"
	}
	return v.Extractor
}

var fbStats = regexp.MustCompile(`^[\d.,]+[KMB萬億]?\s*(views|次觀看|次播放)\s*·\s*[\d.,]+[KMB萬億]?\s*(reactions|個心情)\s*\|\s*`)

// cleanTitle 處理 Facebook 這類用貼文內文當標題的網站：
// 去掉「9.6K views · 277 reactions | 」開頭與「 | 粉專名稱」結尾，過長時取第一句或截短。
func cleanTitle(title, channel string) string {
	t := fbStats.ReplaceAllString(title, "")
	if channel != "" {
		t = strings.TrimSuffix(t, " | "+channel)
	}
	t = strings.TrimSpace(t)
	const limit = 60
	r := []rune(t)
	if len(r) <= limit {
		return t
	}
	for i, c := range r[:limit] {
		if i >= 8 && strings.ContainsRune("。！？!?", c) {
			return string(r[:i+1])
		}
	}
	return strings.TrimSpace(string(r[:limit])) + "…"
}

func readSubs(work string) string {
	files, _ := filepath.Glob(filepath.Join(work, "sub*.vtt"))
	// 依偏好排序：繁中 → 其他中文 → 英文
	prefs := []string{".zh-Hant", ".zh-TW", ".zh-HK", ".zh", ".en"}
	for _, pref := range prefs {
		for _, f := range files {
			if strings.Contains(filepath.Base(f), pref) {
				if b, err := os.ReadFile(f); err == nil {
					if t := vtt.ToText(string(b)); t != "" {
						return t
					}
				}
			}
		}
	}
	return ""
}

func findAudio(work string) string {
	files, _ := filepath.Glob(filepath.Join(work, "audio.*"))
	for _, f := range files {
		if !strings.HasSuffix(f, ".part") && !strings.HasSuffix(f, ".ytdl") {
			return f
		}
	}
	return ""
}

// buildDoc 組出完整的 .md 內容，並回傳檔名（不含副檔名）。
// AI 給的短標題當檔名、原標題放進 aliases；「相關：」裡在 lib 清單內的名稱寫成 [[雙向連結]]。
func buildDoc(c Content, provider, template, summary string, withText bool, now time.Time, lib ai.Library) (string, string) {
	body, tr := ai.SplitTrailer(summary)
	name := noteName(c.Title, tr.ShortTitle)
	var aliases []string
	if name != c.Title {
		aliases = []string{c.Title}
	}
	var b strings.Builder
	b.WriteString(frontMatter(c, provider, template, now, aliases, tr.Tags))
	b.WriteString(videoEmbed(c))
	fmt.Fprintf(&b, "> 來源：%s\n", c.Source)
	fmt.Fprintf(&b, "> %s｜摘要：%s｜版型：%s｜整理日期：%s\n\n", infoLine(c), provider, template, now.Format("2006-01-02"))
	b.WriteString(strings.TrimSpace(body))
	b.WriteString("\n")
	b.WriteString(relatedSection(tr.Related, lib, name))
	if withText {
		b.WriteString("\n---\n\n## 完整逐字稿\n\n")
		b.WriteString(c.Text)
		b.WriteString("\n")
	}
	return b.String(), name
}

// infoLine 是筆記開頭資訊行裡依來源不同的部分。
func infoLine(c Content) string {
	if c.Kind == source.Media {
		return fmt.Sprintf("長度：%s｜逐字稿：%s", fmtDuration(c.Duration), c.TextSource)
	}
	if c.Kind.Spoken() {
		return fmt.Sprintf("頻道：%s｜長度：%s｜逐字稿：%s", c.Author, fmtDuration(c.Duration), c.TextSource)
	}
	var parts []string
	if c.Author != "" {
		parts = append(parts, "作者："+c.Author)
	}
	if c.SiteName != "" {
		parts = append(parts, "網站："+c.SiteName)
	}
	if c.Pages > 0 {
		parts = append(parts, fmt.Sprintf("頁數：%d", c.Pages))
	}
	parts = append(parts, "內文："+c.TextSource)
	return strings.Join(parts, "｜")
}

// videoExt 是 Facebook 等網站常把上傳檔名當標題時留下的副檔名。
var videoExt = regexp.MustCompile(`(?i)\.(mp4|mov|m4v|mkv|webm|avi)$`)

// hashtag 是標題裡的「#Shorts」「#醫師來解答」這類 hashtag。
var hashtag = regexp.MustCompile(`#[^\s#（）()「」]*`)

// noteName 決定筆記檔名：優先用 AI 給的短標題，否則用影片標題。
// 去掉 hashtag、影片副檔名，以及 Obsidian 連結會誤判的 # ^ [ ] |，讓檔名能放進 [[ ]]。
func noteName(title, short string) string {
	clean := func(s string) string {
		s = hashtag.ReplaceAllString(s, "")
		s = videoExt.ReplaceAllString(strings.TrimSpace(s), "")
		s = strings.Map(func(r rune) rune {
			if strings.ContainsRune("#^[]|", r) {
				return -1
			}
			return r
		}, s)
		// hashtag 拿掉後常留下空括號
		s = strings.NewReplacer("（）", "", "()", "").Replace(s)
		return fsutil.SafeName(s)
	}
	if n := []rune(strings.TrimSpace(short)); len(n) >= 4 && len(n) <= 40 {
		if c := clean(short); c != "untitled" {
			return c
		}
	}
	return clean(title)
}

// relatedSection 產生「🔗 相關筆記」段落，只保留 lib 清單裡真的存在的名稱，主題索引排第一。
func relatedSection(related []string, lib ai.Library, self string) string {
	var index, notes []string
	seen := map[string]bool{self: true}
	for _, n := range related {
		if seen[n] || !lib.Has(n) {
			continue
		}
		seen[n] = true
		if lib.IsIndex(n) {
			index = append(index, n)
		} else if len(notes) < 3 {
			notes = append(notes, n)
		}
	}
	if len(index)+len(notes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n---\n## 🔗 相關筆記\n")
	if len(index) > 0 {
		b.WriteString("- 主題索引：[[" + strings.Join(index, "]]、[[") + "]]\n")
	}
	for _, n := range notes {
		b.WriteString("- [[" + n + "]]\n")
	}
	return b.String()
}

// frontMatter 產生 Obsidian 用的 YAML 屬性。固定標籤 yt-recap 與網站名稱，其餘是 AI 依內容給的主題標籤。
func frontMatter(c Content, provider, template string, now time.Time, aliases, aiTags []string) string {
	site := c.Site
	if site == "" {
		site = string(c.Kind)
	}
	tags := ai.NormalizeTags(append([]string{"yt-recap", site}, aiTags...))
	kind := c.Kind
	if kind == "" {
		kind = source.Video
	}
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "title: %s\n", yamlStr(c.Title))
	fmt.Fprintf(&b, "type: %s\n", kind)
	fmt.Fprintf(&b, "source: %s\n", yamlStr(c.Source))
	if kind.Spoken() {
		if kind == source.Video || c.Author != "" {
			fmt.Fprintf(&b, "channel: %s\n", yamlStr(c.Author))
		}
		fmt.Fprintf(&b, "duration: %s\n", yamlStr(fmtDuration(c.Duration)))
		fmt.Fprintf(&b, "transcript: %s\n", yamlStr(c.TextSource))
	} else {
		if c.Author != "" {
			fmt.Fprintf(&b, "author: %s\n", yamlStr(c.Author))
		}
		if c.SiteName != "" {
			fmt.Fprintf(&b, "site: %s\n", yamlStr(c.SiteName))
		}
		if c.Pages > 0 {
			fmt.Fprintf(&b, "pages: %d\n", c.Pages)
		}
	}
	fmt.Fprintf(&b, "provider: %s\n", yamlStr(provider))
	fmt.Fprintf(&b, "template: %s\n", yamlStr(template))
	fmt.Fprintf(&b, "created: %s\n", now.Format("2006-01-02"))
	if len(aliases) > 0 {
		b.WriteString("aliases:\n")
		for _, a := range aliases {
			fmt.Fprintf(&b, "  - %s\n", yamlStr(a))
		}
	}
	b.WriteString("tags:\n")
	for _, t := range tags {
		fmt.Fprintf(&b, "  - %s\n", yamlStr(t))
	}
	b.WriteString("---\n\n")
	return b.String()
}

// yamlStr 用雙引號包字串；YAML 的雙引號字串接受 Go 的跳脫寫法。
func yamlStr(s string) string { return strconv.Quote(s) }

// videoEmbed 產生「點封面開影片」的 Markdown：[![標題](封面)](影片網址)。
// Markdown 不能直接嵌入播放器，所以用 YouTube 預設封面 hqdefault.jpg（每支影片都有）包在連結裡。
// 其他網站（例如 Facebook）的封面網址有簽章會過期，所以不放封面，來源行已有連結。
func videoEmbed(c Content) string {
	if c.VideoID == "" {
		return ""
	}
	alt := strings.NewReplacer("[", "\\[", "]", "\\]").Replace(c.Title)
	watch := "https://www.youtube.com/watch?v=" + c.VideoID
	return fmt.Sprintf("[![%s](https://img.youtube.com/vi/%s/hqdefault.jpg)](%s)\n\n", alt, c.VideoID, watch)
}

// uniquePath 檔名重複時加上 (2)、(3)…
func uniquePath(p string) string {
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		c := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(c); errors.Is(err, os.ErrNotExist) {
			return c
		}
	}
}

// fmtDuration 把秒數轉成 1:02:03 或 4:05。
func fmtDuration(sec float64) string {
	t := int(sec + 0.5)
	h, m, s := t/3600, t%3600/60, t%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}
