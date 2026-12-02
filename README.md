# YouTube 學習筆記（Go + Wails 版）

貼上 YouTube 網址 → 本機下載與轉錄 → AI CLI 產生繁體中文學習筆記 → 存成本機 `.md`，並上傳成 Google 文件。
不需要安裝 Claude 桌面版，可以打包成 macOS `.app` 和 Windows `.exe`。

使用者安裝說明（含功能流程圖）：[docs/install-guide.html](docs/install-guide.html)，線上版：https://claude.ai/artifact/F2Fk3GCXSfwaDDZ7q5jZfX （私人頁面，需分享後他人才能開啟）。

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
YTS_LIVE=1 go test ./internal/installer -run TestLiveResolve -v  # 查詢真實下載網址與校驗碼（不下載）
```

## 專案結構

```
main.go                    Wails 視窗設定
app.go                     綁定給前端的方法（設定、環境檢查、佇列、模型下載）與事件
drive.go                   Drive 登入／登出／匯入用戶端，以及給 pipeline 用的上傳器
install.go                 一鍵安裝／更新 yt-dlp 的綁定與事件
internal/
  procs/                   執行子程序：逐行輸出、取消時結束整個程序樹、Windows 隱藏主控台視窗
  tools/                   尋找 yt-dlp / ffmpeg / whisper-cli / AI CLI；組合 PATH；Whisper 模型下載
  ai/                      AI CLI 供應商（Claude / Gemini / Codex）、長逐字稿分段摘要
  pipeline/                每支影片的處理流程
  installer/               一鍵安裝 yt-dlp / ffmpeg / whisper-cli（下載 + SHA-256 驗證 + 解壓；Mac 有 brew 就用 brew）
  download/                共用下載：.part → 校驗 → 改名
  gdrive/                  Google Drive：OAuth（loopback + PKCE）、token 存系統鑰匙圈、資料夾、上傳 Google 文件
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

## 摘要版型

在「處理」或「設定」選擇版型，決定筆記的段落結構與呈現方式。版型直接放進提示詞，所以三家 CLI 都適用。

| 版型 | 適合 |
|---|---|
| 學習筆記（預設） | 一般課程、知識型影片 |
| 重點速覽 | 3 分鐘看完：一句話結論、5 個重點、一張總表 |
| 康乃爾筆記 | 線索／筆記兩欄表格加總結與自我測驗，適合複習 |
| 教學步驟 | 操作教學：準備事項、編號步驟、常見錯誤、檢查清單 |
| 問答複習卡 | 問答卡、選擇題與解析 |
| 演講／訪談重點 | 演講、Podcast、訪談：論點、金句、觀點對照 |

**自訂版型**：「設定 → 開啟自訂版型資料夾」（`<設定資料夾>/YouTubeStudy/templates/`），每個 `.md` 檔是一個版型，
第一次開啟會放一個範例。檔案開頭可加 `name:`、`description:`（用 `---` 包起來），沒有的話以檔名當名稱。
所有版型都會附上共用規則：只根據逐字稿、修正同音錯字，而且只用 Google 文件也能保留的 Markdown（標題、清單、表格、引用、粗體），
不用 HTML 或 Mermaid。App 內的摘要預覽會即時排版，也可以切換成 Markdown 原文或一鍵複製。

## 與 Artifact 版的對應

| Artifact | Go 版 |
|---|---|
| `desktop` capability | `internal/procs` + `os/exec` |
| `sample`（Claude） | `internal/ai`（本機 CLI，可切換三家） |
| `mcp` → Google Drive | `internal/gdrive`（Drive REST API + OAuth，scope `drive.file`） |
| `localStorage` | `settings.json` / `history.json` |
| `notifications` | 尚未實作 |

## 一鍵安裝工具

「環境檢查」頁的「一鍵安裝缺少的工具」，或各工具旁的「安裝」按鈕。全部裝到 app 自己的資料夾
（`<使用者設定資料夾>/YouTubeStudy/bin`），不需要系統管理員權限，也不依賴 winget。

| 工具 | Windows x64 | Windows ARM64 | macOS |
|---|---|---|---|
| yt-dlp | GitHub `yt-dlp.exe` | GitHub `yt-dlp_arm64.exe` | 有 brew → `brew install`；沒有 → GitHub `yt-dlp_macos` |
| ffmpeg | gyan.dev release essentials（只取 `ffmpeg.exe`、`ffprobe.exe`） | 同左（x64，模擬執行） | 有 brew → `brew install ffmpeg`；沒有 → 提示安裝 Homebrew |
| whisper-cli | GitHub `whisper-bin-x64.zip`（含 DLL，放在 `bin/whisper/`） | `whisper-bin-win-cpu-arm64.zip`（原生 ARM） | 有 brew → `brew install whisper-cpp`；沒有 → 提示安裝 Homebrew |

- **校驗**：GitHub 檔案使用 release API 提供的 SHA-256 digest；API 被限流時，yt-dlp 改用官方 `SHA2-256SUMS`；
  ffmpeg 使用 gyan.dev 的 `.sha256`。不符就刪除，不會留下檔案。
- **whisper.cpp 注意**：正式版（例如 `v1.9.6`）**不附執行檔**，zip 在 `bNNNN` 預發布版。
  所以 `releases/latest/download/whisper-bin-x64.zip`（Artifact 版的做法）現在會失敗；這裡改為掃描最近 15 個 release。
- 解壓時只取檔名寫入目標資料夾，不會因 zip 內的 `../` 寫到外面。
- **更新 yt-dlp**：自己下載的 → 重新下載最新版（有校驗）；brew 安裝的 → `brew upgrade yt-dlp`；其他 → `yt-dlp -U`。
  影片資訊步驟失敗時，錯誤訊息會提示更新 yt-dlp。

## Google Drive

### 運作方式
- 權限只用 `drive.file`（非敏感範圍，不需 Google 安全審查）。app **只能看到自己建立的檔案**，
  所以會在雲端硬碟根目錄建立 app 專用的 `Study` 資料夾，不會沿用手動建立的同名資料夾。
- 登入：在 `127.0.0.1:<隨機埠>` 接收回呼，PKCE + state 檢查，5 分鐘逾時，可取消。
- token 存在系統鑰匙圈（macOS Keychain / Windows 認證管理員），access token 自動更新後寫回。
- 上傳：multipart，`text/markdown` 讓 Drive 轉成 Google 文件；回 400 時改用 `text/plain`。429 / 5xx 重試兩次。
- 資料夾 ID 快取在設定檔；資料夾被刪除或移到垃圾桶時自動重找／重建。
- **Drive 失敗不影響本機筆記**：步驟顯示錯誤，`.md` 仍然保留。

### 取得 OAuth 用戶端（每個發佈者做一次）
1. [Google Cloud Console](https://console.cloud.google.com/) 建立專案。
2. 「API 和服務 → 程式庫」啟用 **Google Drive API**。
3. 「OAuth 同意畫面」：外部、填 app 名稱與聯絡信箱，範圍加入 `https://www.googleapis.com/auth/drive.file`。
   **發布狀態改為「正式版」**：留在「測試中」的話，refresh token 7 天就會失效。
4. 「憑證 → 建立憑證 → OAuth 用戶端 ID」→ 應用程式類型選 **桌面應用程式** → 下載 JSON。
5. 兩種用法擇一：
   - 使用者在 app 的「設定 → Google Drive → 匯入 client_secret.json…」
   - 發佈者把用戶端內建進執行檔，使用者只要按「登入」：
     ```bash
     wails build -ldflags "-X youtube-study/internal/gdrive.DefaultClientID=<id> -X youtube-study/internal/gdrive.DefaultClientSecret=<secret>"
     ```
     （依 Google 文件，桌面應用程式的 client secret 不視為機密。）

## 待辦

### 第二階段
- [ ] Google Drive 真實帳號實測（目前以模擬伺服器測試 OAuth 流程、資料夾、上傳、重試、格式退回）
- [ ] Drive：同標題文件已存在時改名或覆蓋的選項
- [ ] 「從逐字稿重試」：摘要失敗時讀 `.work/<id>/transcript.txt` 重跑
- [ ] 系統通知、縮到系統匣背景執行
- [ ] 偵測 NVIDIA（`nvidia-smi`）改用 cuBLAS 版 whisper；ARM64 Windows 提示

### 需要在 Win11 實機驗證
- [ ] `YouTubeStudy.exe` 能否啟動（需要 WebView2，Win11 內建）
- [ ] yt-dlp 中文標題（已設定 `--encoding utf-8` + `PYTHONIOENCODING=utf-8`）
- [ ] npm 安裝的 `gemini.cmd` / `codex.cmd` 透過 stdin 傳入提示詞
- [ ] 停止按鈕：`taskkill /T` 能否結束 `.cmd → node.exe` 整串子程序
- [ ] 中文使用者名稱路徑
- [ ] Windows 認證管理員存取 token、OAuth 回呼時防火牆是否跳出提示（只監聽 127.0.0.1，預期不會）
- [ ] SmartScreen：未簽章的 exe 第一次執行要按「其他資訊 → 仍要執行」
- [ ] 一鍵安裝實際下載與執行（目前用模擬伺服器測試解壓與校驗、用真實 API 驗證下載網址）：
      whisper zip 內的實際資料夾結構與 DLL、gyan zip 結構、Defender 是否攔截新下載的 exe

### 發佈
- [x] App 圖示（`build/appicon.png`、`build/windows/icon.ico`）
- [ ] Windows 簽章或上架 Microsoft Store（MSIX）
- [ ] macOS 公證（Apple Developer 帳號）
