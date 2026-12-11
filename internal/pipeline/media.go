package pipeline

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"yt-recap/internal/config"
	"yt-recap/internal/source"
	"yt-recap/internal/tools"
)

// acquireMedia 處理本機影音檔：讀取檔案資訊 → 轉 WAV → Whisper。原始檔案不會被修改或刪除。
func acquireMedia(ctx context.Context, path string, s config.Settings, r Reporter, run runFunc) (Content, error) {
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
	wt, err := findWhisperTools(s)
	if err != nil {
		r.Step(StepRead, "error", err.Error())
		return Content{}, err
	}
	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	duration := probeDuration(ctx, path, s, run)
	r.Step(StepRead, "done", fmt.Sprintf("%s｜%s", title, fmtDuration(duration)))

	work, err := newWork(s, mediaID(path, st))
	if err != nil {
		return Content{}, err
	}
	text, err := transcribeAudio(path, work, wt, s, r, run)
	if err != nil {
		return Content{}, err
	}
	c := mediaContent(path, title, duration, text)
	c.work = work
	return c, nil
}

func mediaContent(path, title string, duration float64, text string) Content {
	return Content{
		Kind: source.Media, Title: title, Site: string(source.Media), Source: path,
		Duration: duration, Text: text, TextSource: "Whisper",
	}
}

// mediaID 用路徑、大小與修改時間產生暫存資料夾名稱：同一個檔案重跑會用同一個資料夾。
func mediaID(path string, st os.FileInfo) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	h := sha1.Sum([]byte(fmt.Sprintf("%s|%d|%d", abs, st.Size(), st.ModTime().UnixNano())))
	return "file-" + hex.EncodeToString(h[:6])
}

// probeDuration 用 ffprobe 讀影音長度（秒）。找不到 ffprobe 或讀不到時回傳 0，不影響處理。
func probeDuration(ctx context.Context, path string, s config.Settings, run runFunc) float64 {
	ffprobe := tools.Find("ffprobe", s.ToolPaths["ffprobe"])
	if ffprobe == "" || ctx.Err() != nil {
		return 0
	}
	res, err := run(ffprobe, []string{"-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", path}, nil)
	if err != nil {
		return 0
	}
	d, _ := strconv.ParseFloat(strings.TrimSpace(res.Stdout), 64)
	return d
}

// expandHome 把開頭的 ~ 換成使用者家目錄。
func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}
