// Package ai 透過本機 AI CLI（Claude Code、Antigravity CLI、Codex CLI）產生摘要。
//
// 提示詞預設從 stdin 傳入，不放在命令列參數：
//   - 避開 Windows 命令列 32K 字元上限
//   - 避開 .cmd 腳本（npm 安裝的 CLI）的引號跳脫問題
//
// 例外：Antigravity CLI（agy）沒有文件記載 -p 搭配一般 stdin，所以設定 PromptFlag，
// 把提示詞當成該旗標的參數傳入；agy 是原生執行檔，沒有 .cmd 跳脫問題，
// 但仍受 Windows 32K 上限限制，因此 MaxChars / ChunkChars 設得比較小。
//
// CLI 使用各自的登入狀態（訂閱或 API key），app 本身不保存任何金鑰。
package ai

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"unicode/utf16"

	"youtube-study/internal/procs"
	"youtube-study/internal/tools"
)

// Provider 是一個可設定的 CLI 供應商。使用者可以在設定檔修改 Args。
type Provider struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Command    string   `json:"command"`              // 執行檔名稱或完整路徑
	Args       []string `json:"args"`                 // 提示詞從 stdin 傳入（除非設定 PromptFlag）
	PromptFlag string   `json:"promptFlag,omitempty"` // 非空白時，提示詞改成 <PromptFlag> <提示詞> 接在 Args 後面
	MaxChars   int      `json:"maxChars"`             // 逐字稿超過這個長度就分段
	ChunkChars int      `json:"chunkChars"`           // 每段長度
	InstallTip string   `json:"installTip"`
}

// Defaults 是內建的三個供應商。
func Defaults() []Provider {
	return []Provider{
		{
			ID: "claude", Name: "Claude（Claude Code CLI）", Command: "claude",
			Args:     []string{"-p", "--output-format", "text"},
			MaxChars: 45000, ChunkChars: 30000,
			InstallTip: "安裝 Claude Code：https://claude.com/claude-code ，安裝後在終端機執行一次 claude 登入。",
		},
		{
			// Gemini CLI 已停止維護，改用 Antigravity CLI（agy）。ID 維持 gemini，舊設定的選擇不受影響。
			ID: "gemini", Name: "Gemini（Antigravity CLI）", Command: "agy",
			Args:       []string{"--output-format", "text"},
			PromptFlag: "-p",
			MaxChars:   20000, ChunkChars: 14000, // 提示詞走命令列參數，要留在 Windows 32K 上限內
			InstallTip: "安裝 Antigravity CLI：macOS 執行 curl -fsSL https://antigravity.google/cli/install.sh | bash ；Windows PowerShell 執行 irm https://antigravity.google/cli/install.ps1 | iex 。安裝後在終端機執行一次 agy 登入。",
		},
		{
			ID: "codex", Name: "ChatGPT（Codex CLI）", Command: "codex",
			Args:     []string{"exec", "--skip-git-repo-check", "--sandbox", "read-only", "-"},
			MaxChars: 45000, ChunkChars: 30000,
			InstallTip: "npm install -g @openai/codex ，安裝後在終端機執行一次 codex 登入。",
		},
	}
}

// maxWindowsPromptArg 是提示詞當成參數時的上限（Windows 整條命令列 32767 個 UTF-16 字元，扣掉執行檔路徑與其他參數）。
const maxWindowsPromptArg = 30000

// Status 回報 CLI 是否找得到。
type Status struct {
	Provider
	Path      string `json:"path"`
	Available bool   `json:"available"`
}

// Check 回傳每個供應商的狀態。
func Check(providers []Provider) []Status {
	out := make([]Status, 0, len(providers))
	for _, p := range providers {
		path := tools.Find(p.Command, p.Command) // Command 可以是名稱或完整路徑
		out = append(out, Status{Provider: p, Path: path, Available: path != ""})
	}
	return out
}

// Run 把 prompt 從 stdin 送給 CLI，回傳 stdout。onChunk 會逐行收到輸出（串流預覽）。
// workDir 應該是空的暫存資料夾，避免 CLI 讀到其他專案的檔案。
func Run(ctx context.Context, p Provider, prompt, workDir string, onChunk func(string)) (string, error) {
	path := tools.Find(p.Command, p.Command)
	if path == "" {
		return "", fmt.Errorf("找不到 %s（%s）。%s", p.Name, p.Command, p.InstallTip)
	}
	if workDir != "" {
		_ = os.MkdirAll(workDir, 0o755)
	}
	args := p.Args
	var stdin io.Reader = strings.NewReader(prompt)
	if p.PromptFlag != "" {
		if runtime.GOOS == "windows" && len(utf16.Encode([]rune(prompt))) > maxWindowsPromptArg {
			return "", fmt.Errorf("%s 的提示詞太長，超過 Windows 命令列上限。請在「設定 → 進階」調低 maxChars / chunkChars。", p.Name)
		}
		args = append(append([]string{}, p.Args...), p.PromptFlag, prompt)
		stdin = nil
	}
	res, err := procs.Run(ctx, path, args, procs.Options{
		Dir:   workDir,
		Env:   tools.Env(),
		Stdin: stdin,
		OnLine: func(stream, line string) {
			if stream == "stdout" && onChunk != nil {
				onChunk(line + "\n")
			}
		},
	})
	if err != nil {
		if ctx.Err() == nil && looksLikeAuthError(res.Stderr+res.Stdout) {
			return "", fmt.Errorf("%s 尚未登入。請先在終端機執行一次 %s 完成登入。", p.Name, p.Command)
		}
		return "", err
	}
	text := strings.TrimSpace(res.Stdout)
	if text == "" {
		return "", fmt.Errorf("%s 沒有輸出內容。%s", p.Name, strings.TrimSpace(res.Stderr))
	}
	return text, nil
}

func looksLikeAuthError(s string) bool {
	s = strings.ToLower(s)
	for _, k := range []string{"authenticat", "not logged in", "login required", "please log in", "invalid api key", "unauthorized"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}
