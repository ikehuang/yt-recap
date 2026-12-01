// Package ai 透過本機 AI CLI（Claude Code、Gemini CLI、Codex CLI）產生摘要。
//
// 提示詞一律從 stdin 傳入，不放在命令列參數：
//   - 避開 Windows 命令列 32K 字元上限
//   - 避開 .cmd 腳本（npm 安裝的 CLI）的引號跳脫問題
//
// CLI 使用各自的登入狀態（訂閱或 API key），app 本身不保存任何金鑰。
package ai

import (
	"context"
	"fmt"
	"os"
	"strings"

	"youtube-study/internal/procs"
	"youtube-study/internal/tools"
)

// Provider 是一個可設定的 CLI 供應商。使用者可以在設定檔修改 Args。
type Provider struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Command    string   `json:"command"`    // 執行檔名稱或完整路徑
	Args       []string `json:"args"`       // 提示詞從 stdin 傳入
	MaxChars   int      `json:"maxChars"`   // 逐字稿超過這個長度就分段
	ChunkChars int      `json:"chunkChars"` // 每段長度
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
			ID: "gemini", Name: "Gemini（Gemini CLI）", Command: "gemini",
			Args:     []string{"--skip-trust", "-p", "請依照上方的指示完成任務，只輸出結果。"},
			MaxChars: 300000, ChunkChars: 200000,
			InstallTip: "npm install -g @google/gemini-cli ，安裝後在終端機執行一次 gemini 登入。",
		},
		{
			ID: "codex", Name: "ChatGPT（Codex CLI）", Command: "codex",
			Args:     []string{"exec", "--skip-git-repo-check", "--sandbox", "read-only", "-"},
			MaxChars: 45000, ChunkChars: 30000,
			InstallTip: "npm install -g @openai/codex ，安裝後在終端機執行一次 codex 登入。",
		},
	}
}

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
	res, err := procs.Run(ctx, path, p.Args, procs.Options{
		Dir:   workDir,
		Env:   tools.Env(),
		Stdin: strings.NewReader(prompt),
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
