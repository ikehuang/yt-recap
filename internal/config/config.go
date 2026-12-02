// Package config 讀寫設定檔與歷史紀錄（JSON，放在使用者設定資料夾）。
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"youtube-study/internal/ai"
	"youtube-study/internal/tools"
)

// Settings 對應原本存在 localStorage 的偏好設定。
type Settings struct {
	OutputDir         string            `json:"outputDir"`         // 預設 ~/YouTube-Study
	Language          string            `json:"language"`          // zh / en / ja / auto
	UseSubtitles      bool              `json:"useSubtitles"`      // 優先用 YouTube 人工字幕
	KeepAudio         bool              `json:"keepAudio"`         // 保留 .work/<id>/
	IncludeTranscript bool              `json:"includeTranscript"` // 筆記附上完整逐字稿
	WhisperModel      string            `json:"whisperModel"`      // 名稱（small）或完整路徑；空白 = 自動
	Provider          string            `json:"provider"`          // claude / gemini / codex
	Template          string            `json:"template"`          // 摘要版型 ID（內建或 custom:<檔名>）
	Providers         []ai.Provider     `json:"providers"`
	ToolPaths         map[string]string `json:"toolPaths"` // 手動指定 yt-dlp / ffmpeg / whisper-cli 路徑

	// Google Drive
	DriveEnabled      bool   `json:"driveEnabled"`
	DriveFolder       string `json:"driveFolder"`       // 雲端硬碟根目錄下的資料夾名稱，預設 Study
	DriveFolderID     string `json:"driveFolderId"`     // 快取，失效時自動重找
	DriveClientID     string `json:"driveClientId"`     // 空白 = 使用內建用戶端（若有）
	DriveClientSecret string `json:"driveClientSecret"` // 桌面應用程式的 secret 依 Google 文件不屬機密
}

// HistoryItem 是一筆處理紀錄。
type HistoryItem struct {
	Title     string `json:"title"`
	URL       string `json:"url"`
	Path      string `json:"path"`
	Provider  string `json:"provider"`
	Source    string `json:"source"` // Whisper / YouTube 字幕
	Date      string `json:"date"`
	DriveLink string `json:"driveLink,omitempty"`
}

const maxHistory = 20

var mu sync.Mutex

func settingsPath() string { return filepath.Join(tools.AppDir(), "settings.json") }
func historyPath() string  { return filepath.Join(tools.AppDir(), "history.json") }

// Default 回傳預設設定。
func Default() Settings {
	home, _ := os.UserHomeDir()
	return Settings{
		OutputDir:         filepath.Join(home, "YouTube-Study"),
		Language:          "zh",
		UseSubtitles:      true,
		IncludeTranscript: true,
		Provider:          "claude",
		Template:          ai.DefaultTemplateID,
		Providers:         ai.Defaults(),
		DriveFolder:       "Study",
		ToolPaths:         map[string]string{},
	}
}

// Load 讀取設定；檔案不存在或損毀時用預設值。
func Load() Settings {
	mu.Lock()
	defer mu.Unlock()
	s := Default()
	if b, err := os.ReadFile(settingsPath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	// 新版本加了供應商時，補進舊設定檔
	have := map[string]bool{}
	for _, p := range s.Providers {
		have[p.ID] = true
	}
	for _, p := range ai.Defaults() {
		if !have[p.ID] {
			s.Providers = append(s.Providers, p)
		}
	}
	if s.ToolPaths == nil {
		s.ToolPaths = map[string]string{}
	}
	if s.Template == "" {
		s.Template = ai.DefaultTemplateID
	}
	if s.DriveFolder == "" {
		s.DriveFolder = "Study"
	}
	return s
}

// Save 寫入設定。
func Save(s Settings) error {
	mu.Lock()
	defer mu.Unlock()
	return writeJSON(settingsPath(), s)
}

// Update 讀取最新設定、修改後寫回（避免背景工作覆蓋使用者剛儲存的設定）。
func Update(fn func(*Settings)) (Settings, error) {
	s := Load()
	fn(&s)
	return s, Save(s)
}

// FindProvider 依 ID 找供應商設定。
func (s Settings) FindProvider(id string) (ai.Provider, bool) {
	for _, p := range s.Providers {
		if p.ID == id {
			return p, true
		}
	}
	return ai.Provider{}, false
}

// History 讀取歷史紀錄（新的在前）。
func History() []HistoryItem {
	mu.Lock()
	defer mu.Unlock()
	var h []HistoryItem
	if b, err := os.ReadFile(historyPath()); err == nil {
		_ = json.Unmarshal(b, &h)
	}
	return h
}

// AddHistory 加入一筆紀錄，最多保留 20 筆。
func AddHistory(item HistoryItem) error {
	h := History()
	h = append([]HistoryItem{item}, h...)
	if len(h) > maxHistory {
		h = h[:maxHistory]
	}
	mu.Lock()
	defer mu.Unlock()
	return writeJSON(historyPath(), h)
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
