// Package tools 尋找外部執行檔與 Whisper 模型。
//
// 從 Finder / 開始功能表啟動的 GUI app 拿不到 shell 的 PATH，
// 所以這裡自己組一份 PATH：系統 PATH + 各平台常見位置 + 登入 shell 的 PATH（Mac）。
// 子程序也用這份 PATH 執行，否則 codex 這類 `#!/usr/bin/env node` 腳本會找不到 node。
package tools

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	pathOnce sync.Once
	pathDirs []string
)

// AppDir 是 app 自己的資料夾（設定檔、自動下載的工具）。
func AppDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "YouTubeStudy")
}

// BinDir 放 app 自己下載的執行檔，優先順序最高。
func BinDir() string { return filepath.Join(AppDir(), "bin") }

// SearchPath 回傳合併後的 PATH 資料夾清單（已去重）。
func SearchPath() []string {
	pathOnce.Do(func() {
		home, _ := os.UserHomeDir()
		var dirs []string
		dirs = append(dirs, BinDir(), filepath.Join(BinDir(), "whisper"), filepath.Join(BinDir(), "poppler", "bin"))
		dirs = append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
		if runtime.GOOS == "windows" {
			local := os.Getenv("LOCALAPPDATA")
			dirs = append(dirs,
				filepath.Join(local, "Microsoft", "WinGet", "Links"),
				filepath.Join(home, "scoop", "shims"),
				filepath.Join(os.Getenv("APPDATA"), "npm"), // npm 全域 CLI（codex）
				filepath.Join(local, "agy", "bin"),         // Antigravity CLI（agy）
				filepath.Join(home, ".local", "bin"),       // Claude Code 原生安裝
			)
		} else {
			dirs = append(dirs,
				"/opt/homebrew/bin", "/usr/local/bin",
				filepath.Join(home, ".local", "bin"),
				filepath.Join(home, ".npm-global", "bin"),
				filepath.Join(home, ".bun", "bin"),
			)
			dirs = append(dirs, loginShellPath()...)
		}
		pathDirs = dedupe(dirs)
	})
	return pathDirs
}

// Env 回傳給子程序用的環境變數（PATH 換成合併後的版本）。
func Env() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "PATH") {
			continue
		}
		out = append(out, kv)
	}
	out = append(out, "PATH="+strings.Join(SearchPath(), string(os.PathListSeparator)))
	if runtime.GOOS == "windows" {
		out = append(out, "PYTHONIOENCODING=utf-8") // yt-dlp 輸出中文標題
	}
	return out
}

// Find 依序找：使用者指定路徑 → 合併 PATH → 平台特殊位置。找不到回傳 ""。
func Find(name, override string) string {
	if override != "" {
		if isFile(override) {
			return override
		}
	}
	for _, dir := range SearchPath() {
		for _, cand := range candidates(name) {
			p := filepath.Join(dir, cand)
			if isFile(p) {
				return p
			}
		}
	}
	if runtime.GOOS == "windows" {
		home, _ := os.UserHomeDir()
		roots := []string{filepath.Join(home, ".whisper")}
		if name == "ffmpeg" {
			roots = append(roots, filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WinGet", "Packages"))
		}
		for _, root := range roots {
			if p := findRecursive(root, name+".exe", 6); p != "" {
				return p
			}
		}
	}
	return ""
}

func candidates(name string) []string {
	if runtime.GOOS != "windows" {
		return []string{name}
	}
	return []string{name + ".exe", name + ".cmd", name + ".bat"}
}

func findRecursive(root, file string, maxDepth int) string {
	var found string
	base := strings.Count(root, string(os.PathSeparator))
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || found != "" {
			return fs.SkipDir
		}
		if d.IsDir() && strings.Count(p, string(os.PathSeparator))-base > maxDepth {
			return fs.SkipDir
		}
		if !d.IsDir() && strings.EqualFold(d.Name(), file) {
			found = p
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// loginShellPath 讀取使用者 shell 的 PATH（含 nvm、pyenv 等 .zshrc 設定）。
func loginShellPath() []string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	const mark = "__YTS_PATH__"
	out, err := exec.CommandContext(ctx, shell, "-ilc", `printf '`+mark+`%s`+mark+`' "$PATH"`).Output()
	if err != nil && len(out) == 0 {
		return nil
	}
	s := string(out)
	i := strings.Index(s, mark)
	j := strings.LastIndex(s, mark)
	if i < 0 || j <= i {
		return nil
	}
	return filepath.SplitList(s[i+len(mark) : j])
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range in {
		if d == "" {
			continue
		}
		key := d
		if runtime.GOOS == "windows" {
			key = strings.ToLower(d)
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, d)
		}
	}
	return out
}
