package main

import (
	"context"
	"errors"
	"sync"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"youtube-study/internal/config"
	"youtube-study/internal/installer"
	"youtube-study/internal/tools"
)

// 安裝一次只跑一個；進度用事件回報：
//
//	install-log      字串
//	install-progress {tool, done, total}（total = -1 表示無法得知，例如 brew）
//	install-done     {tool, path, error}
var (
	installMu     sync.Mutex
	installCancel context.CancelFunc
)

type installReporter struct{ ctx context.Context }

func (r installReporter) Log(line string) { wruntime.EventsEmit(r.ctx, "install-log", line) }
func (r installReporter) Progress(tool string, done, total int64) {
	wruntime.EventsEmit(r.ctx, "install-progress", map[string]any{"tool": tool, "done": done, "total": total})
}

func (a *App) beginInstall() (context.Context, func(), error) {
	installMu.Lock()
	defer installMu.Unlock()
	if installCancel != nil {
		return nil, nil, errors.New("已經有安裝在進行中")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	installCancel = cancel
	return ctx, func() {
		installMu.Lock()
		installCancel = nil
		installMu.Unlock()
		cancel()
	}, nil
}

// InstallTools 在背景依序安裝指定工具；names 為空時安裝所有缺少的工具。
func (a *App) InstallTools(names []string) error {
	ctx, done, err := a.beginInstall()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		s := config.Load()
		for _, n := range installer.Tools {
			if tools.Find(n, s.ToolPaths[n]) == "" {
				names = append(names, n)
			}
		}
	}
	go func() {
		defer done()
		r := installReporter{a.ctx}
		for _, n := range names {
			if ctx.Err() != nil {
				break
			}
			path, err := installer.Install(ctx, n, r)
			msg := ""
			if err != nil {
				msg = err.Error()
				if ctx.Err() != nil {
					msg = "已取消"
				}
			}
			wruntime.EventsEmit(a.ctx, "install-done", map[string]any{"tool": n, "path": path, "error": msg})
		}
		wruntime.EventsEmit(a.ctx, "install-finished")
	}()
	return nil
}

// UpdateYtDlp 更新 yt-dlp（下載失敗、YouTube 改版時使用）。
func (a *App) UpdateYtDlp() error {
	ctx, done, err := a.beginInstall()
	if err != nil {
		return err
	}
	go func() {
		defer done()
		err := installer.UpdateYtDlp(ctx, installReporter{a.ctx})
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		wruntime.EventsEmit(a.ctx, "install-done", map[string]any{"tool": "yt-dlp", "path": tools.Find("yt-dlp", ""), "error": msg})
		wruntime.EventsEmit(a.ctx, "install-finished")
	}()
	return nil
}

func (a *App) CancelInstall() {
	installMu.Lock()
	defer installMu.Unlock()
	if installCancel != nil {
		installCancel()
	}
}
