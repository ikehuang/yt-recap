# YT Recap — 影片、網頁、PDF 學習筆記（Go + Wails）

貼上 YouTube／Facebook 影片網址、網頁文章網址，或加入 PDF、本機影音檔 → 本機下載、轉錄或擷取文字 → AI CLI 產生繁體中文學習筆記 → 存成本機 `.md`。
要同步到 Google Drive，把輸出資料夾設在「Google Drive 電腦版」的雲端硬碟資料夾裡即可，app 本身不連線 Google。
不需要安裝 Claude 桌面版，可以打包成 macOS `.app` 和 Windows `.exe`。

使用者安裝說明（含功能流程圖）：[docs/install-guide.html](docs/install-guide.html)。

## 使用介紹影片

[![YT Recap 使用介紹](https://img.youtube.com/vi/iezZy5de688/hqdefault.jpg)](https://youtu.be/iezZy5de688)

▶️ 在 YouTube 觀看：<https://youtu.be/iezZy5de688>

> **免責聲明**：本工具僅供個人學習使用。下載與轉錄影片內容時，請遵守 YouTube 服務條款與內容的著作權，
> 不要散布下載的音訊或逐字稿。本專案與 YouTube／Google 沒有任何關聯。

## 開發

需要：Go 1.26+、Node 18+、Wails v2（`go install github.com/wailsapp/wails/v2/cmd/wails@latest`）

> 編譯出來的 macOS app 能支援的最低版本由 Go 版本決定：Go 1.27 需要 macOS 13 Ventura 以上（Go 1.26 是 macOS 12）。
> 發佈的 dmg 用 Go 1.27 編譯，所以安裝說明寫 macOS 13 以上；換 Go 版本時記得一併更新。

```bash
wails dev                                # 開發模式（熱重載）
wails build                              # macOS → build/bin/yt-recap.app
wails build -platform windows/amd64      # Windows → build/bin/YT-Recap.exe（可在 Mac 交叉編譯）
wails build -platform windows/amd64 -nsis  # Windows 安裝程式（需要 makensis）
go test ./internal/...                   # 單元測試
YTS_LIVE=1 go test ./internal/ai -run TestLive -v        # 實際呼叫已登入的 AI CLI
YTS_LIVE=1 go test ./internal/pipeline -run TestLive -v  # 端到端：下載 → Whisper → AI → .md
YTS_LIVE=1 go test ./internal/installer -run TestLiveResolve -v  # 查詢真實下載網址與校驗碼（不下載）
```

### 更新這台 Mac 上的 app

```bash
scripts/update-mac.sh          # git pull → 單元測試 → 建置 universal 版 → 取代 /Applications/YT Recap.app → 重新開啟
scripts/update-mac.sh --dmg    # 另外在 build/bin 打包一份 dmg（給別人安裝用）
scripts/update-mac.sh --help   # 其他選項：--no-pull、--skip-tests、--build-only、-y
```

app 執行中時會先詢問再關閉它。設定、歷史紀錄、自訂版型與工具都在 `~/Library/Application Support/YouTubeStudy`，更新不會動到。

## 專案結構

```
main.go                    Wails 視窗設定
app.go                     綁定給前端的方法（設定、環境檢查、佇列、模型下載）與事件
install.go                 一鍵安裝／更新 yt-dlp 的綁定與事件
internal/
  procs/                   執行子程序：逐行輸出、取消時結束整個程序樹、Windows 隱藏主控台視窗
  tools/                   尋找 yt-dlp / ffmpeg / whisper-cli / AI CLI；組合 PATH；Whisper 模型下載
  ai/                      AI CLI 供應商（Claude / Gemini（Antigravity CLI）/ Codex）、版型、依來源調整的提示詞、長文分段摘要
  source/                  判斷輸入是影片、網頁、PDF 還是本機影音檔
  pipeline/                處理流程：各來源取得文字（影片、影音檔、網頁、PDF）→ 共用的 AI 摘要與存檔
  web/                     下載網頁、擷取內文轉成 Markdown
  installer/               一鍵安裝 yt-dlp / ffmpeg / whisper-cli 與選用的 poppler（下載 + SHA-256 驗證 + 解壓；Mac 有 brew 就用 brew）
  download/                共用下載：.part → 校驗 → 改名
  vtt/                     WebVTT 字幕轉純文字
  fsutil/                  跨平台安全檔名
  config/                  settings.json、history.json（放在使用者設定資料夾/YouTubeStudy）
frontend/                  原生 HTML/JS 介面（Vite）
```

## Facebook 影片

公開的 Facebook 影片與 Reels（例如 `https://www.facebook.com/watch/?v=...`）也能處理，一樣透過 yt-dlp 下載。
Facebook 沒有字幕，所以一律用 Whisper 轉錄。Facebook 用貼文內文當標題，app 會去掉「觀看次數 · 心情數 |」開頭與粉專名稱結尾，
過長時取第一句或截到 60 字。筆記開頭不放封面（Facebook 封面網址會過期），來源行有原始連結。
貼文內文（最多 2000 字）會一起交給 AI，只用來核對 Whisper 可能聽錯的人名、專案名稱與網址；筆記內容仍以逐字稿為主，附在文末的逐字稿保持原樣。
私人或社團影片需要登入，目前不支援。

## 網頁文章

一般網頁網址（YouTube、Facebook、Vimeo、Bilibili 以外的網站）會當成文章處理：下載網頁 → 擷取內文 → AI 整理。
內文用 [go-readability](https://codeberg.org/readeck/go-readability) 擷取，轉成保留標題、清單、表格與連結的 Markdown，
圖片、選單、頁尾與廣告會被拿掉；Big5 等舊編碼會自動轉成 UTF-8。不需要安裝額外工具。

- 筆記屬性的 `type` 是 `web`，另有 `author`、`site`；固定標籤是 `yt-recap` 和 `web`。
- **不附原文**：「筆記附上完整逐字稿」只適用影片與影音檔，網頁筆記只留來源連結。
- 內文少於 200 字，或網頁標示自己是影音頁（`og:type` 為 video/music）時，會改試 yt-dlp（例如 Podcast、其他影片網站）。
  影音頁 yt-dlp 也無法處理時，退回整理網頁上的文字。
- **不支援**：需要登入的頁面、付費牆、內容由 JavaScript 載入的網頁。網址指向 PDF 時會改用下面的 PDF 流程。

## PDF

本機 PDF（貼上路徑、「加入檔案…」或拖進視窗）與指向 PDF 的網址都可以處理：讀取檔案資訊 → 擷取文字 → AI 整理。

- 需要 poppler 的 `pdftotext` / `pdfinfo`。「環境檢查」把它列為**選用**工具（沒裝不影響影片功能，「一鍵安裝缺少的工具」也不會裝它），
  按它旁邊的「安裝」：macOS 用 `brew install poppler`；Windows 下載 [poppler-windows](https://github.com/oschwartz10612/poppler-windows)
  （約 45 MB，有 SHA-256 校驗），裝到 `bin/poppler/bin`，字元對應資料放在 `bin/poppler/share/poppler`（中文 PDF 需要）。
- 每頁開頭會加上「【第 N 頁】」，AI 會在重點後面用「（p.N）」標出頁碼，方便回頭查原文。
- 標題用 PDF 內建的標題；沒有或是「Microsoft Word - xxx.docx」「untitled」這類值時改用檔名（網址則用網址最後一段）。
- 筆記屬性的 `type` 是 `pdf`，另有 `author`、`pages`；固定標籤是 `yt-recap` 和 `pdf`。**不附原文**。
- **不支援**：掃描版或純圖片的 PDF（平均每頁少於 50 字會直接說明，不做 OCR）、有開啟密碼的 PDF。網址下載的 PDF 上限 100 MB。

## 本機影音檔

本機的錄音、錄影檔（mp3、m4a、wav、aac、flac、ogg、opus、wma、mp4、mov、m4v、mkv、webm、avi）也能整理成筆記：
在輸入框貼上檔案路徑，按「加入檔案…」選檔，或直接把檔案拖進視窗。流程是 ffmpeg 轉檔 → Whisper 轉錄 → AI 整理，
不會修改或刪除原始檔案。筆記屬性的 `type` 是 `media`，固定標籤是 `yt-recap` 和 `media`，標題用檔名。
Windows「複製為路徑」帶的雙引號和 `file://` 網址都可以直接貼上。

## AI CLI

提示詞預設從 **stdin** 傳入（避開 Windows 32K 命令列上限與 `.cmd` 跳脫問題）；
Antigravity CLI 沒有文件記載 stdin 用法，所以改用 `-p <提示詞>` 參數，並把分段上限調小以留在 32K 內。
CLI 使用自己的登入狀態，app 不保存金鑰。參數可在「設定 → 進階」以 JSON 修改。

| 供應商 | 預設指令 | 狀態 |
|---|---|---|
| Claude | `claude -p --output-format text` | ✅ Mac 實測通過（含端到端） |
| Gemini | `agy --output-format text -p "<提示詞>"`（Antigravity CLI；Gemini CLI 已停止維護） | ✅ Mac 實測通過（含端到端）, ✅ Win11 實測通過（含端到端） |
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
| 文章重點 | 網頁文章、報告、PDF：核心論點、關鍵資料、作者立場、可以怎麼用 |
| 食譜 | 料理影片、食譜文章：份量時間、材料表、備料、烹調步驟（火候與判斷熟度）、訣竅、購物清單 |

**自訂版型**：「設定 → 開啟自訂版型資料夾」（`<設定資料夾>/YouTubeStudy/templates/`），每個 `.md` 檔是一個版型，
第一次開啟會放一個範例。檔案開頭可加 `name:`、`description:`（用 `---` 包起來），沒有的話以檔名當名稱。
所有版型都會附上共用規則：只根據逐字稿或內文（影音另外要求修正同音錯字，PDF 要求標出頁碼），而且只用 Google 文件也能保留的 Markdown（標題、清單、表格、引用、粗體），
不用 HTML 或 Mermaid。App 內的摘要預覽會即時排版，也可以切換成 Markdown 原文或一鍵複製。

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
  所以 `releases/latest/download/whisper-bin-x64.zip` 現在會失敗；這裡改為掃描最近 15 個 release。
- 解壓時只取檔名寫入目標資料夾，不會因 zip 內的 `../` 寫到外面。
- **更新 yt-dlp**：自己下載的 → 重新下載最新版（有校驗）；brew 安裝的 → `brew upgrade yt-dlp`；其他 → `yt-dlp -U`。
  影片資訊步驟失敗時，錯誤訊息會提示更新 yt-dlp。

## Google Drive

app 不做 Google 登入或 API 上傳。安裝 [Google Drive 電腦版](https://www.google.com/drive/download/)，
在「設定 → 輸出資料夾 → 選擇…」選它的雲端硬碟資料夾（例如 macOS 的
`~/Library/CloudStorage/GoogleDrive-<帳號>/我的雲端硬碟/Study`、Windows 的 `G:\我的雲端硬碟\Study`），
筆記就會自動同步。檔案在 Drive 上是 `.md`，不會轉成 Google 文件。

> 注意：處理中的暫存檔放在 `<輸出資料夾>/.work/`，也會被同步，處理完成後就會刪除（勾選「保留音訊與暫存檔」時除外）。

## 待辦

### 第二階段
- [ ] 「從逐字稿重試」：摘要失敗時讀 `.work/<id>/transcript.txt` 重跑
- [ ] 系統通知、縮到系統匣背景執行
- [ ] 偵測 NVIDIA（`nvidia-smi`）改用 cuBLAS 版 whisper；ARM64 Windows 提示

### 需要在 Win11 實機驗證
- [ ] npm 安裝的 `codex.cmd` 透過 stdin 傳入提示詞
- [ ] Antigravity CLI（`agy`）以 `-p` 參數傳入中文長提示詞、`%LOCALAPPDATA%\agy\bin` 路徑
- [ ] 停止按鈕：`taskkill /T` 能否結束 `.cmd → node.exe` 整串子程序
- [ ] 中文使用者名稱路徑
- [ ] SmartScreen：未簽章的 exe 第一次執行要按「其他資訊 → 仍要執行」
- [ ] 一鍵安裝實際下載與執行（目前用模擬伺服器測試解壓與校驗、用真實 API 驗證下載網址）：
      whisper zip 內的實際資料夾結構與 DLL、gyan zip 結構、Defender 是否攔截新下載的 exe
- [ ] poppler-windows：`pdftotext.exe` 能否找到 `bin/poppler/share/poppler` 的中文字元對應資料（zip 結構已用真實檔案在 Mac 上驗證過）
- [ ] 拖放檔案、「加入檔案…」選檔視窗，以及 Windows「複製為路徑」貼上帶引號的路徑

### 發佈
- [x] App 圖示（`build/appicon.png`、`build/windows/icon.ico`）
- [ ] Windows 簽章或上架 Microsoft Store（MSIX）
- [ ] macOS 公證（Apple Developer 帳號）

## 授權

[MIT](LICENSE)
