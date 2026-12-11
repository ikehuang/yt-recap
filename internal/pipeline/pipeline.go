// Package pipeline 是每支影片的處理流程：
// 影片資訊 → 字幕 / 下載音訊 → 16 kHz WAV → Whisper → AI 摘要 → 本機 .md。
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
)

// Reporter 把進度送到介面。
type Reporter interface {
	Step(step, status, detail string) // status: running / done / skipped / error
	Progress(pct float64, label string)
	Log(line string)
	SummaryChunk(text string)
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

// Run 處理一支影片。
func Run(ctx context.Context, url string, s config.Settings, r Reporter) (*Result, error) {
	ytdlp := tools.Find("yt-dlp", s.ToolPaths["yt-dlp"])
	if ytdlp == "" {
		return nil, errors.New("找不到 yt-dlp，請先到「環境檢查」安裝")
	}
	provider, ok := s.FindProvider(s.Provider)
	if !ok {
		return nil, fmt.Errorf("未知的 AI 供應商：%s", s.Provider)
	}
	env := tools.Env()
	run := func(bin string, args []string, onLine func(string, string)) (procs.Result, error) {
		r.Log("$ " + filepath.Base(bin) + " " + strings.Join(args, " "))
		return procs.Run(ctx, bin, args, procs.Options{Env: env, OnLine: onLine})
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
		return nil, err
	}
	info, err := parseInfo(res.Stdout)
	if err != nil {
		r.Step(StepInfo, "error", err.Error())
		return nil, err
	}
	r.Step(StepInfo, "done", fmt.Sprintf("%s｜%s｜%s", info.Title, info.Channel, fmtDuration(info.Duration)))

	work := filepath.Join(s.OutputDir, ".work", info.ID)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	cleanup := func() {
		if !s.KeepAudio {
			_ = os.RemoveAll(work)
		}
	}

	// 2. 現成字幕
	var transcript, source string
	if s.UseSubtitles {
		r.Step(StepSubtitles, "running", "")
		_, err := run(ytdlp, ytArgs("--skip-download", "--write-subs",
			"--sub-langs", "zh-Hant.*,zh-TW,zh-HK,zh.*,zh-Hans.*,en.*",
			"--sub-format", "vtt", "-o", filepath.Join(work, "sub"), url), nil)
		if err == nil {
			if text := readSubs(work); text != "" {
				transcript, source = text, info.siteName()+" 字幕"
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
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
			return nil, err
		}
		source = "Whisper"
	} else {
		for _, st := range []string{StepDownload, StepConvert, StepTranscribe} {
			r.Step(st, "skipped", "使用字幕")
		}
	}
	// 先把逐字稿存起來，摘要失敗時之後可以重試
	_ = os.WriteFile(filepath.Join(work, "transcript.txt"), []byte(transcript), 0o644)

	// 6. AI 摘要
	r.Step(StepSummarize, "running", provider.Name)
	r.Progress(-1, "AI 整理中…")
	aiDir := filepath.Join(work, "ai") // 空資料夾，避免 CLI 讀到其他檔案
	tmpl := ai.FindTemplate(s.Template)
	// 輸出資料夾既有的標籤與筆記：讓 AI 沿用標籤、挑相關筆記做雙向連結
	meta := ai.Meta{Title: info.Title, Channel: info.Channel, Library: ai.LoadLibrary(s.OutputDir)}
	if !info.isYouTube() {
		// Facebook 等網站的貼文內文常寫有正確的專案名稱與網址，讓 AI 修正 Whisper 聽錯的專有名詞。
		// YouTube 說明多半是贊助與連結，先不加。
		meta.Description = info.Description
	}
	summary, err := ai.Summarize(ctx, provider, tmpl, meta,
		transcript, aiDir, r.SummaryChunk, func(msg string) { r.Step(StepSummarize, "running", msg) })
	if err != nil {
		r.Step(StepSummarize, "error", err.Error())
		return nil, fmt.Errorf("AI 摘要失敗（逐字稿保留在 %s）：%w", work, err)
	}
	r.Step(StepSummarize, "done", "")

	// 7. 寫入本機 .md
	r.Step(StepSave, "running", "")
	doc, name := buildDoc(url, info, source, provider.Name, tmpl.Name, summary, transcript, s.IncludeTranscript, time.Now(), meta.Library)
	path := uniquePath(filepath.Join(s.OutputDir, name+".md"))
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		r.Step(StepSave, "error", err.Error())
		return nil, err
	}
	r.Step(StepSave, "done", path)
	cleanup()
	r.Progress(100, "完成")
	return &Result{Title: info.Title, Path: path, Source: source, Provider: provider.Name}, nil
}

type runFunc func(bin string, args []string, onLine func(string, string)) (procs.Result, error)

var (
	dlPct      = regexp.MustCompile(`\[download\]\s+([\d.]+)%`)
	whisperPct = regexp.MustCompile(`progress\s*=\s*(\d+)%`)
)

// 步驟 3–5：下載音訊 → 轉 WAV → Whisper
func transcribe(ytdlp string, ytArgs func(...string) []string, url, work string,
	s config.Settings, r Reporter, run runFunc) (string, error) {

	ffmpeg := tools.Find("ffmpeg", s.ToolPaths["ffmpeg"])
	whisper := tools.Find("whisper-cli", s.ToolPaths["whisper-cli"])
	model := tools.PickModel(s.WhisperModel)
	switch {
	case ffmpeg == "":
		return "", errors.New("找不到 ffmpeg，請先到「環境檢查」安裝")
	case whisper == "":
		return "", errors.New("找不到 whisper-cli，請先到「環境檢查」安裝")
	case model == "":
		return "", errors.New("沒有 Whisper 模型，請先到「環境檢查」下載")
	}

	// 3. 下載音訊
	r.Step(StepDownload, "running", "")
	_, err := run(ytdlp, ytArgs("--newline", "-f", "bestaudio",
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

	// 4. 轉 16 kHz 單聲道 WAV
	r.Step(StepConvert, "running", "")
	wav := filepath.Join(work, "audio16k.wav")
	if _, err := run(ffmpeg, []string{"-nostdin", "-loglevel", "error", "-y",
		"-i", audio, "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", wav}, nil); err != nil {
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
func buildDoc(url string, info videoInfo, source, provider, template, summary, transcript string, withTranscript bool, now time.Time, lib ai.Library) (string, string) {
	body, tr := ai.SplitTrailer(summary)
	name := noteName(info.Title, tr.ShortTitle)
	var aliases []string
	if name != info.Title {
		aliases = []string{info.Title}
	}
	var b strings.Builder
	b.WriteString(frontMatter(url, info, source, provider, template, now, aliases, tr.Tags))
	b.WriteString(videoEmbed(info))
	fmt.Fprintf(&b, "> 來源：%s\n", url)
	fmt.Fprintf(&b, "> 頻道：%s｜長度：%s｜逐字稿：%s｜摘要：%s｜版型：%s｜整理日期：%s\n\n",
		info.Channel, fmtDuration(info.Duration), source, provider, template, now.Format("2006-01-02"))
	b.WriteString(strings.TrimSpace(body))
	b.WriteString("\n")
	b.WriteString(relatedSection(tr.Related, lib, name))
	if withTranscript {
		b.WriteString("\n---\n\n## 完整逐字稿\n\n")
		b.WriteString(transcript)
		b.WriteString("\n")
	}
	return b.String(), name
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
func frontMatter(url string, info videoInfo, source, provider, template string, now time.Time, aliases, aiTags []string) string {
	site := "youtube"
	if !info.isYouTube() {
		site = strings.ToLower(info.Extractor)
	}
	tags := ai.NormalizeTags(append([]string{"yt-recap", site}, aiTags...))
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "title: %s\n", yamlStr(info.Title))
	fmt.Fprintf(&b, "source: %s\n", yamlStr(url))
	fmt.Fprintf(&b, "channel: %s\n", yamlStr(info.Channel))
	fmt.Fprintf(&b, "duration: %s\n", yamlStr(fmtDuration(info.Duration)))
	fmt.Fprintf(&b, "transcript: %s\n", yamlStr(source))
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
func videoEmbed(info videoInfo) string {
	if info.ID == "" || !info.isYouTube() {
		return ""
	}
	alt := strings.NewReplacer("[", "\\[", "]", "\\]").Replace(info.Title)
	watch := "https://www.youtube.com/watch?v=" + info.ID
	return fmt.Sprintf("[![%s](https://img.youtube.com/vi/%s/hqdefault.jpg)](%s)\n\n", alt, info.ID, watch)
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
