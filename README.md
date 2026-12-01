# YouTube 學習筆記（Go + Wails 版）

貼上 YouTube 網址 → 本機下載與轉錄 → AI CLI 產生繁體中文學習筆記 → 存成本機 `.md`。
不需要安裝 Claude 桌面版，可以打包成 macOS `.app` 和 Windows `.exe`。

## 開發

需要：Go 1.23+、Node 18+、Wails v2（`go install github.com/wailsapp/wails/v2/cmd/wails@latest`）

```bash
wails dev                                # 開發模式（熱重載）
wails build                              # macOS → build/bin/youtube-study.app
wails build -platform windows/amd64      # Windows → build/bin/YouTubeStudy.exe（可在 Mac 交叉編譯）
wails build -platform windows/amd64 -nsis  # Windows 安裝程式（需要 makensis）
go test ./internal/...                   # 單元測試
YTS_LIVE=1 go test ./internal/ai -run TestLive -v        # 實際呼叫已登入的 AI CLI
YTS_LIVE=1 go test ./internal/pipeline -run TestLive -v  # 端到端：下載 → Whisper → AI → .md
```

## 專案結構

```
main.go                    Wails 視窗設定
app.go                     綁定給前端的方法（設定、環境檢查、佇列、模型下載）與事件
internal/
  procs/                   執行子程序：逐行輸出、取消時結束整個程序樹、Windows 隱藏主控台視窗
  tools/                   尋找 yt-dlp / ffmpeg / whisper-cli / AI CLI；組合 PATH；Whisper 模型下載
  ai/                      AI CLI 供應商（Claude / Gemini / Codex）、長逐字稿分段摘要
  pipeline/                每支影片的處理流程
  vtt/                     WebVTT 字幕轉純文字
  fsutil/                  跨平台安全檔名
  config/                  settings.json、history.json（放在使用者設定資料夾/YouTubeStudy）
frontend/                  原生 HTML/JS 介面（Vite）
```

## AI CLI

提示詞一律從 **stdin** 傳入（避開 Windows 32K 命令列上限與 `.cmd` 跳脫問題），
CLI 使用自己的登入狀態，app 不保存金鑰。參數可在「設定 → 進階」以 JSON 修改。

| 供應商 | 預設指令 | 狀態 |
|---|---|---|
| Claude | `claude -p --output-format text` | ✅ Mac 實測通過（含端到端） |
| Gemini | `gemini --skip-trust -p "<指示>"` | ⚠️ 已確認參數可執行；本機未登入，摘要內容尚未實測 |
| ChatGPT | `codex exec --skip-git-repo-check --sandbox read-only -` | ❓ 本機未安裝，參數未驗證 |

CLI 在每支影片的空白暫存資料夾（`.work/<id>/ai`）中執行，避免讀到其他檔案。

## 與 Artifact 版的對應

| Artifact | Go 版 |
|---|---|
| `desktop` capability | `internal/procs` + `os/exec` |
| `sample`（Claude） | `internal/ai`（本機 CLI，可切換三家） |
| `mcp` → Google Drive | **第二階段**（Drive API + OAuth，scope `drive.file`） |
| `localStorage` | `settings.json` / `history.json` |
| `notifications` | 尚未實作 |

## 待辦

### 第二階段
- [ ] Google Drive：OAuth（loopback）、找／建立 `Study` 資料夾、上傳為 Google 文件；token 存系統鑰匙圈（`zalando/go-keyring`）
- [ ] 一鍵安裝工具：直接下載 yt-dlp / ffmpeg / whisper.cpp 到 `BinDir()`，不依賴 brew / winget
- [ ] 「從逐字稿重試」：摘要失敗時讀 `.work/<id>/transcript.txt` 重跑
- [ ] 系統通知、縮到系統匣背景執行
- [ ] 偵測 NVIDIA（`nvidia-smi`）改用 cuBLAS 版 whisper；ARM64 Windows 提示

### 需要在 Win11 實機驗證
- [ ] `YouTubeStudy.exe` 能否啟動（需要 WebView2，Win11 內建）
- [ ] yt-dlp 中文標題（已設定 `--encoding utf-8` + `PYTHONIOENCODING=utf-8`）
- [ ] npm 安裝的 `gemini.cmd` / `codex.cmd` 透過 stdin 傳入提示詞
- [ ] 停止按鈕：`taskkill /T` 能否結束 `.cmd → node.exe` 整串子程序
- [ ] 中文使用者名稱路徑
- [ ] SmartScreen：未簽章的 exe 第一次執行要按「其他資訊 → 仍要執行」

### 發佈
- [ ] App 圖示（`build/appicon.png`、`build/windows/icon.ico`）
- [ ] Windows 簽章或上架 Microsoft Store（MSIX）
- [ ] macOS 公證（Apple Developer 帳號）
