# 計畫：網頁、PDF 與本機檔案來源

目標：除了 YouTube／Facebook 影片，也能把**網頁文章**、**PDF**、**本機影音檔**整理成同樣格式的筆記，
沿用現有的 AI 摘要、版型、分段整理、標籤統一、Obsidian 相關筆記與輸出資料夾。

## 設計原則

- **只有「取得文字」這一段依來源不同**，後半段（摘要 → 筆記 → 存檔 → 歷史紀錄）全部共用。
- 現有影片流程的行為與輸出**完全不變**（`doc_test.go` 的預期輸出不改）。
- 跟現有工具一樣：外部程式走 `procs.Run` + `tools.Env()`，安裝走 `internal/installer`（`.part` → SHA-256 → 改名）。
- 每個階段一個分支、一個 PR，可以分開測試與合併。

## 架構調整

### 1. 來源判斷 `internal/source`

`Detect(input string) Kind`，輸入可以是網址或本機路徑：

| 輸入 | Kind | 流程 |
|---|---|---|
| youtube.com、youtu.be、facebook.com、fb.watch | `video` | 現有流程（yt-dlp） |
| 本機 `.mp3 .m4a .wav .aac .flac .mp4 .mov .mkv .webm` | `media` | ffmpeg → Whisper |
| 本機 `.pdf`，或網址回應 `Content-Type: application/pdf` | `pdf` | pdftotext |
| 其他 `http(s)://` 網址 | `web` | 下載 HTML → 擷取內文；內文太少時改試 yt-dlp（可能是 Vimeo、Podcast 等影音頁） |

### 2. 共用的內容結構

```go
// pipeline.Content 是任何來源整理前的共同格式。
type Content struct {
    Kind        source.Kind
    ID          string  // 暫存資料夾名稱：影片 ID；網頁／檔案用網址或路徑+修改時間的雜湊
    Title       string
    Author      string  // 頻道／作者／網站
    Site        string  // youtube / facebook / web / pdf / media（也是固定標籤）
    Source      string  // 原始網址或檔案路徑
    Duration    float64 // 影音才有
    Pages       int     // PDF 才有
    Description string  // 只用來核對專有名詞（現有 Facebook 行為）
    Text        string  // 逐字稿或內文
    TextSource  string  // 「YouTube 字幕」「Whisper」「網頁內文」「PDF 文字」
}
```

`pipeline.Run` 拆成兩段：

- `acquire(ctx, input, …) (Content, error)`：依 Kind 分派。現有的 info／subtitles／download／convert／transcribe 搬進 `acquireVideo`。
- `finish(ctx, Content, …) (*Result, error)`：現有的 summarize／save，`buildDoc`、`frontMatter` 改吃 `Content`。

### 3. 步驟清單改成依來源而定

`job-start` 事件多帶 `steps`，前端 `STEPS` 改成依事件內容畫出：

| 來源 | 步驟 |
|---|---|
| 影片 | 影片資訊 → 尋找字幕 → 下載音訊 → 轉檔 → Whisper 轉錄 → AI 整理 → 儲存筆記（不變） |
| 本機影音 | 讀取檔案 → 轉檔 → Whisper 轉錄 → AI 整理 → 儲存筆記 |
| 網頁 | 下載網頁 → 擷取內文 → AI 整理 → 儲存筆記 |
| PDF | 讀取檔案（或下載）→ 擷取文字 → AI 整理 → 儲存筆記 |

### 4. 提示詞依來源調整用詞

- `Template.Instructions()` 開頭的「YouTube 影片逐字稿」改成依 Kind：影片逐字稿／網頁文章／PDF 文件。
- `commonRules` 的「逐字稿是語音辨識結果，請修正同音錯字」只在影音來源加上；文字來源改成「只根據內文，不要補充內文沒有的資訊」。
- `Meta.header()`：影片寫「影片標題／頻道」，網頁寫「文章標題／作者／網站」，PDF 寫「文件標題／作者／頁數」。
- 分段整理的提示詞（`summarize.go`）把「長影片逐字稿」換成依來源的用詞。
- 內建版型裡寫死「影片」的字（例如「依影片段落分小節」）改成中性的「內容」；另外新增一個 **「文章重點」** 版型（論點、證據、作者立場、可以怎麼用）。

### 5. 筆記格式

- Front matter 新增 `type: video|web|pdf|media`。`duration` 只放影音，`pages` 只放 PDF，`channel` 在文字來源改叫 `author`，網頁另加 `site`。
- 固定標籤：`yt-recap` + `Site`（`web`、`pdf`、`media`）。
- 開頭資訊行依來源調整；網頁沒有封面圖。
- PDF 有分頁符號 `\f`，擷取時插入「【第 N 頁】」，請 AI 在重點後面標頁碼，方便回頭查原文。

## 各來源實作細節

### 本機影音

- 跳過 yt-dlp，直接 ffmpeg 轉 16 kHz WAV → Whisper（沿用現有的 `transcribe` 後半段，拆出 `transcribeFile`）。
- 標題用檔名，片長用 `ffprobe`（Windows 安裝 ffmpeg 時已一併放進來；macOS brew 的 ffmpeg 也有）。

### 網頁

- `net/http` 下載：逾時 30 秒、上限 10 MB、正常的瀏覽器 User-Agent。
- 編碼：用 `golang.org/x/net/html/charset` 轉 UTF-8（台灣有些舊網站是 Big5）。
- 擷取內文：`github.com/go-shiori/go-readability`（MIT，純 Go，不用安裝外部工具），
  再把內文 HTML 轉成保留標題、清單、表格的 Markdown（`github.com/JohannesKaufmann/html-to-markdown`），讓 AI 看得出文章結構。
- 標題／作者／網站名稱：readability 結果，沒有時用 `og:title`、`og:site_name`、`author` meta。
- 內文少於 200 字：先試 yt-dlp（也許是影音頁），還是不行就報錯：「抓不到內文，可能需要登入、有付費牆，或內容由 JavaScript 載入」。
- **不支援**：需要登入的頁面、付費牆、純 JavaScript 渲染的網頁（不內建瀏覽器，保持 app 輕量）。

### PDF

- 工具：poppler 的 `pdftotext -layout -enc UTF-8` 與 `pdfinfo`（標題、作者、頁數）。中日韓字型與 CMap 處理比純 Go 套件可靠。
- 安裝：
  - macOS：`brew install poppler`（跟 ffmpeg、whisper 一樣只走 Homebrew）。
  - Windows：GitHub `oschwartz10612/poppler-windows` 的 release zip，執行檔要跟 DLL 放在同一個資料夾，裝到 `BinDir()/poppler/`，並加進 `tools.SearchPath()`。ARM64 用 x64 版模擬執行。實作前要先確認它的 release API 有沒有 `digest`，沒有的話要另找校驗方式。
- 「環境檢查」把 pdftotext 列為**選用**工具：沒裝不影響影片功能，只在處理 PDF 時提示安裝。
- 掃描版偵測：平均每頁少於 50 字就報錯「看起來是掃描版 PDF，目前不支援文字辨識（OCR）」。
- 網址指向 PDF 時先下載到暫存資料夾（沿用 `internal/download`，但不做校驗）。

### 考慮過但不採用

- **純 Go 的 PDF 套件**（例如 `ledongthuc/pdf`）：中文 PDF 常常出現亂碼或缺字。
- **把 PDF 直接交給 AI CLI 讀**：只有 Claude Code 確定能讀 PDF，三家供應商的行為會不一致。
- **內建無頭瀏覽器抓網頁**：體積大、跨平台麻煩，對學習筆記的需求來說不划算。

## 介面

- 輸入框提示改成：「貼上網址（YouTube、Facebook、網頁、PDF 連結）或本機檔案路徑，一行一個」。
- 新增「加入檔案…」按鈕：`runtime.OpenMultipleFilesDialog`，篩選影音與 PDF，選好的路徑加進輸入框。
- 拖放檔案：開啟 Wails v2 的 `DragAndDrop.EnableFileDrop`，前端用 `OnFileDrop` 把路徑加進輸入框。
- 歷史紀錄的「來源」顯示「網頁內文」「PDF 文字」；本機檔案的「開啟原始」改成在 Finder／檔案總管顯示。
- 錯誤訊息「請輸入至少一個影片網址」改成「請輸入至少一個網址或檔案」。

## 分階段

| 階段 | 內容 | 驗證 |
|---|---|---|
| 0 ✅ | 先提交目前未提交的 Obsidian 相關筆記功能（`library.go` 等），從乾淨的狀態開始 | — |
| 1 ✅ | 重構：`Content`、`acquire`／`finish`、動態步驟、提示詞依來源用詞。**影片輸出不變** | 現有單元測試全過；`YTS_LIVE` 跑一次影片端到端 |
| 2 ✅ | 本機影音檔 + 「加入檔案…」+ 拖放 | 用一段本機 m4a、一段 mp4 實測 |
| 3 ✅ | 網頁 | `testdata/` 放幾個 HTML（含 Big5、無內文頁）做單元測試；`YTS_LIVE` 抓一篇真實文章 |
| 4 ✅ | PDF + poppler 安裝 | 分頁標記、掃描版偵測的單元測試；Mac 實測中文 PDF；`TestLiveResolve` 加 poppler |
| 5 ✅ | 「文章重點」版型、README、CLAUDE.md、安裝說明更新 | — |

階段 1 是基礎，2、3、4 之間互不依賴，可以照想要的順序做。

## 已決定（2026-12-12）

1. **網頁／PDF 不附原文**：只留連結（網頁）或檔案路徑（PDF）。「筆記附上完整逐字稿」設定只對影片與本機影音有效，設定頁的說明文字要寫清楚。
2. **先不改名**：維持「YT Recap」，全部階段完成後再處理。設定資料夾 `YouTubeStudy` 不管怎樣都不改。
3. **不做 OCR**：掃描版 PDF 偵測到就報錯說明。
4. **保留 `yt-recap` 標籤**：所有來源的筆記都加，另加來源標籤（`youtube`、`facebook`、`web`、`pdf`、`media`）。
