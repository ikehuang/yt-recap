package tools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"

	"youtube-study/internal/download"
)

// ModelInfo 描述一個 Whisper 模型。
type ModelInfo struct {
	Name      string `json:"name"`
	Path      string `json:"path"` // 已下載時才有
	Installed bool   `json:"installed"`
	SizeHint  string `json:"sizeHint"`
}

// 預設模型順序（與 Artifact 版相同）。
func DefaultModelOrder() []string {
	if runtime.GOOS == "darwin" {
		return []string{"large-v3-turbo", "medium", "small"}
	}
	return []string{"medium-q5_0", "small", "large-v3-turbo-q5_0", "medium"}
}

var sizeHints = map[string]string{
	"small": "466 MB", "medium": "1.5 GB", "medium-q5_0": "514 MB",
	"large-v3-turbo": "1.6 GB", "large-v3-turbo-q5_0": "547 MB",
}

// ModelDirs 是會去找模型的資料夾；第一個是下載目的地。
func ModelDirs() []string {
	home, _ := os.UserHomeDir()
	dirs := []string{filepath.Join(home, ".whisper-models")}
	if runtime.GOOS == "darwin" {
		dirs = append(dirs, "/opt/homebrew/share/whisper-cpp", "/usr/local/share/whisper-cpp")
	}
	return dirs
}

// ListModels 列出預設順序中的模型與安裝狀態。
func ListModels() []ModelInfo {
	var out []ModelInfo
	for _, name := range DefaultModelOrder() {
		m := ModelInfo{Name: name, SizeHint: sizeHints[name]}
		if p := FindModel(name); p != "" {
			m.Path, m.Installed = p, true
		}
		out = append(out, m)
	}
	return out
}

// FindModel 以名稱（例如 "small"）或完整路徑找模型檔。
func FindModel(nameOrPath string) string {
	if nameOrPath == "" {
		return ""
	}
	if isFile(nameOrPath) {
		return nameOrPath
	}
	for _, dir := range ModelDirs() {
		p := filepath.Join(dir, "ggml-"+nameOrPath+".bin")
		if isFile(p) {
			return p
		}
	}
	return ""
}

// PickModel 回傳使用者選的模型，沒有就依預設順序挑第一個已安裝的。
func PickModel(preferred string) string {
	if p := FindModel(preferred); p != "" {
		return p
	}
	for _, name := range DefaultModelOrder() {
		if p := FindModel(name); p != "" {
			return p
		}
	}
	return ""
}

// DownloadModel 從 Hugging Face 下載模型（先存成 .part，完成後才改名）。
func DownloadModel(ctx context.Context, name string, onProgress func(done, total int64)) (string, error) {
	dir := ModelDirs()[0]
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, "ggml-"+name+".bin")
	url := "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-" + name + ".bin"

	if err := download.File(ctx, url, dst, "", onProgress); err != nil {
		return "", err
	}
	return dst, nil
}
