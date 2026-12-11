package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"yt-recap/internal/ai"
	"yt-recap/internal/config"
	"yt-recap/internal/installer"
	"yt-recap/internal/pipeline"
	"yt-recap/internal/source"
	"yt-recap/internal/tools"
)

// App 是綁定給前端呼叫的物件。公開方法都會出現在 frontend/wailsjs/go/main/App.js。
type App struct {
	ctx context.Context

	mu      sync.Mutex
	cancel  context.CancelFunc // 目前佇列；nil = 閒置
	dlAbort context.CancelFunc // 目前模型下載
}

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go tools.SearchPath() // 先在背景讀登入 shell 的 PATH（Mac 約 0.5 秒）
}

// ---------- 設定 ----------

func (a *App) GetSettings() config.Settings { return config.Load() }

// SaveSettings 儲存設定頁內容。
func (a *App) SaveSettings(s config.Settings) error {
	_, err := config.Update(func(cur *config.Settings) { *cur = s })
	return err
}

// ChooseOutputDir 開啟資料夾選擇視窗（例如選 Google Drive 電腦版的同步資料夾）；取消時回傳空字串。
func (a *App) ChooseOutputDir(current string) (string, error) {
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:                "選擇筆記輸出資料夾",
		DefaultDirectory:     current,
		CanCreateDirectories: true,
	})
}

// ChooseFiles 開啟選檔視窗，回傳選到的本機影音檔與 PDF 路徑。
func (a *App) ChooseFiles() ([]string, error) {
	pattern := "*" + strings.Join(source.FileExts(), ";*")
	return wruntime.OpenMultipleFilesDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:   "選擇影音檔或 PDF",
		Filters: []wruntime.FileFilter{{DisplayName: "影音檔、PDF", Pattern: pattern}},
	})
}

func (a *App) ResetProviders() config.Settings {
	s := config.Load()
	s.Providers = ai.Defaults()
	_ = config.Save(s)
	return s
}

func (a *App) History() []config.HistoryItem { return config.History() }

// ---------- 環境檢查 ----------

type ToolStatus struct {
	Name     string           `json:"name"`
	Path     string           `json:"path"`
	Found    bool             `json:"found"`
	Install  installer.Method `json:"install"`
	Managed  bool             `json:"managed"`  // 由本 app 安裝（在 BinDir）
	Optional bool             `json:"optional"` // 選用：只有部分來源需要（例如 PDF）
}

type EnvReport struct {
	OS        string            `json:"os"`
	Arch      string            `json:"arch"`
	Threads   int               `json:"threads"`
	Tools     []ToolStatus      `json:"tools"`
	Models    []tools.ModelInfo `json:"models"`
	Providers []ai.Status       `json:"providers"`
	OutputDir string            `json:"outputDir"`
}

func (a *App) CheckEnv() EnvReport {
	s := config.Load()
	rep := EnvReport{OS: runtime.GOOS, Arch: runtime.GOARCH, Threads: pipeline.Threads(), OutputDir: s.OutputDir}
	add := func(name string, optional bool) {
		p := tools.Find(name, s.ToolPaths[name])
		rep.Tools = append(rep.Tools, ToolStatus{
			Name: name, Path: p, Found: p != "", Install: installer.MethodFor(name),
			Managed: p != "" && strings.HasPrefix(p, tools.BinDir()), Optional: optional,
		})
	}
	for _, name := range installer.Tools {
		add(name, false)
	}
	for _, name := range installer.OptionalTools {
		add(name, true)
	}
	rep.Models = tools.ListModels()
	rep.Providers = ai.Check(s.Providers)
	return rep
}

// ListModels 回傳預設模型清單與下載狀態（設定頁的下拉選單用）。
func (a *App) ListModels() []tools.ModelInfo {
	return tools.ListModels()
}

// DownloadModel 在背景下載模型，進度用 "model-progress" 事件回報。
func (a *App) DownloadModel(name string) error {
	a.mu.Lock()
	if a.dlAbort != nil {
		a.mu.Unlock()
		return errors.New("已經有模型在下載中")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.dlAbort = cancel
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.dlAbort = nil
			a.mu.Unlock()
			cancel()
		}()
		_, err := tools.DownloadModel(ctx, name, func(done, total int64) {
			wruntime.EventsEmit(a.ctx, "model-progress", map[string]any{"name": name, "done": done, "total": total})
		})
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		wruntime.EventsEmit(a.ctx, "model-done", map[string]any{"name": name, "error": msg})
	}()
	return nil
}

func (a *App) CancelDownload() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.dlAbort != nil {
		a.dlAbort()
	}
}

// ---------- 處理佇列 ----------

// Start 依序處理多個網址；單支失敗不影響下一支。
func (a *App) Start(urls []string) error {
	var list []string
	for _, u := range urls {
		if u = strings.TrimSpace(u); u != "" {
			list = append(list, u)
		}
	}
	if len(list) == 0 {
		return errors.New("請輸入至少一個網址或檔案")
	}
	a.mu.Lock()
	if a.cancel != nil {
		a.mu.Unlock()
		return errors.New("目前正在處理中")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.cancel = cancel
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.cancel = nil
			a.mu.Unlock()
			cancel()
			wruntime.EventsEmit(a.ctx, "queue-done")
		}()
		s := config.Load()
		if err := os.MkdirAll(s.OutputDir, 0o755); err != nil {
			wruntime.EventsEmit(a.ctx, "job-error", map[string]any{"index": 0, "error": err.Error()})
			return
		}
		for i, url := range list {
			if ctx.Err() != nil {
				return
			}
			wruntime.EventsEmit(a.ctx, "job-start", map[string]any{"index": i, "total": len(list), "url": url})
			rep := &emitter{ctx: a.ctx, index: i}
			res, err := pipeline.Run(ctx, url, s, rep)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					err = errors.New("已停止")
				}
				wruntime.EventsEmit(a.ctx, "job-error", map[string]any{"index": i, "error": err.Error()})
				continue
			}
			_ = config.AddHistory(config.HistoryItem{
				Title: res.Title, URL: url, Path: res.Path, Provider: res.Provider,
				Source: res.Source, Date: time.Now().Format("2006-01-02 15:04"),
			})
			wruntime.EventsEmit(a.ctx, "job-done", map[string]any{"index": i, "result": res})
		}
	}()
	return nil
}

func (a *App) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
}

// OpenURL 用系統瀏覽器開啟網址（筆記預覽裡的連結）。
func (a *App) OpenURL(u string) {
	if strings.HasPrefix(u, "https://") {
		wruntime.BrowserOpenURL(a.ctx, u)
	}
}

// OpenPath 用系統預設程式開啟檔案或資料夾。
func (a *App) OpenPath(path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("找不到檔案：%s", path)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}

// emitter 把 pipeline 的進度轉成前端事件。
type emitter struct {
	ctx   context.Context
	index int
}

func (e *emitter) Step(step, status, detail string) {
	wruntime.EventsEmit(e.ctx, "step", map[string]any{"index": e.index, "step": step, "status": status, "detail": detail})
}
func (e *emitter) Steps(ids []string) {
	wruntime.EventsEmit(e.ctx, "steps", map[string]any{"index": e.index, "steps": ids})
}
func (e *emitter) Progress(pct float64, label string) {
	wruntime.EventsEmit(e.ctx, "progress", map[string]any{"index": e.index, "pct": pct, "label": label})
}
func (e *emitter) Log(line string) {
	wruntime.EventsEmit(e.ctx, "log", line)
}
func (e *emitter) SummaryChunk(text string) {
	wruntime.EventsEmit(e.ctx, "summary", map[string]any{"index": e.index, "text": text})
}

// ---------- 摘要版型 ----------

// ListTemplates 回傳內建與自訂版型。
func (a *App) ListTemplates() []ai.Template { return ai.LoadTemplates() }

// OpenTemplatesFolder 開啟自訂版型資料夾；第一次開啟時放一個範例檔。
func (a *App) OpenTemplatesFolder() error {
	dir := ai.TemplatesDir()
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		_ = os.WriteFile(filepath.Join(dir, "範例版型.md"), []byte(ai.ExampleTemplate), 0o644)
	}
	return a.OpenPath(dir)
}
