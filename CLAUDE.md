# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

A Wails v2 desktop app (Go backend + vanilla JS/Vite frontend) that turns a YouTube/Facebook URL, a web article URL, a PDF or a local audio/video file into Traditional Chinese (Taiwan) study notes: yt-dlp → subtitles or ffmpeg + whisper-cli (or readability for web pages, pdftotext for PDFs) → a local AI CLI → `.md` on disk. There is no Google API integration: users who want the notes in Drive point the output folder at their Google Drive for desktop sync folder (Settings has a folder picker, `App.ChooseOutputDir`). It replaces an earlier Claude Artifact version and must run on macOS and Windows 11 without Claude Desktop. UI strings, comments, and user-facing errors are written in Traditional Chinese; keep that convention.

## Commands

```bash
wails dev                                   # hot-reload dev app; frontend also served at http://localhost:34115
wails build                                 # macOS .app → build/bin/
wails build -platform windows/amd64 -skipbindings   # cross-compile Windows exe from macOS
GOOS=windows GOARCH=arm64 go build -o /dev/null .   # quick Windows ARM64 compile check
go vet ./... && gofmt -l .
go test ./internal/...                      # unit tests (no network, no external tools)
go test ./internal/vtt -run TestToText -v  # single test
scripts/update-mac.sh [--dmg|--build-only]  # build universal macOS app, replace /Applications/YT Recap.app (asks before quitting it)
```

Release dmgs are universal (`-platform darwin/universal`), not the arm64-only output of a plain `wails build`.

Live tests are skipped unless `YTS_LIVE=1`. They call real services and tools:
- `go test ./internal/ai -run TestLive -v` calls each installed, logged-in AI CLI.
- `go test ./internal/pipeline -run TestLive -v` runs the full pipeline on a 19 s video. Override with `YTS_URL` (a URL or a local file path), `YTS_PROVIDER` and `YTS_TEMPLATE`.
- `go test ./internal/installer -run TestLiveResolve -v` queries the real GitHub and gyan.dev URLs and checksums. It does not download anything.

`frontend/wailsjs/` is generated from the exported methods on the bound Go structs. After changing a bound method's signature or a struct used across the bridge, run `wails build` or `wails dev` to regenerate it.

## Architecture

**Go ↔ frontend bridge.** `main.go` binds a single `*App`. Its exported methods are split across `app.go` (settings, environment check, processing queue, model download) and `install.go` (tool installs). Long-running work happens in goroutines and reports progress through `wruntime.EventsEmit` events, which `frontend/src/main.js` subscribes to with `EventsOn`:
- Files: `App.ChooseFiles` opens a multi-select dialog filtered to `source.MediaExts`; `main.go` enables Wails file drop (`DragAndDrop.EnableFileDrop`, WebView drop disabled) and `main.js` adds dropped paths with `OnFileDrop`.
- Processing: `job-start`, `steps`, `step`, `progress`, `summary`, `log`, `job-done`, `job-error`, `queue-done`.
- Model download: `model-progress`, `model-done`.
- Installs: `install-log`, `install-progress`, `install-done`, `install-finished`.

Only one queue, one install, and one model download can run at a time. Each is guarded by a mutex plus a stored `context.CancelFunc`.

**Pipeline** (`internal/pipeline`). `Run(ctx, input, settings, Reporter)` cleans the input with `source.Clean` (strips quotes, turns `file://` into a path) and asks `source.Detect` for the source kind (`internal/source`: video, media, web, pdf; all four are wired up, see `docs/plan-multi-source.md`). Local paths are recognised by their prefix (`/`, `~`, `C:\`, `\\server`) and classified by extension (`source.MediaExts`, `.pdf`; `source.FileExts()` lists both); `http(s)` URLs on `videoHosts` (YouTube, Facebook, Vimeo, Bilibili) go to yt-dlp, other `http(s)` URLs are `web`, and anything else (e.g. `youtu.be/x` without a scheme) still goes to yt-dlp as before, then runs a kind-specific `acquire…` that returns a `Content` (title, author, text, text source, work dir), then the shared `finish` (summarize → save). Video steps: `info → subtitles → download → convert → transcribe → summarize → save`. Local media (`media.go`): `read → convert → transcribe → summarize → save`; the work dir is `file-<hash of path, size, mtime>`, `ffprobe` gives the duration (0 if missing), and the original file is never touched. `transcribeAudio` (ffmpeg → whisper) is shared by both. Web (`web.go` + `internal/web`): `fetch → extract → summarize → save`. `web.Fetch` (30 s timeout, 10 MB cap, browser User-Agent, `charset.NewReader` to UTF-8, `ErrPDF` for PDFs) and `web.Extract` (readeck go-readability v2, drops img/script/iframe/form…, html-to-markdown v2 with the table plugin). If the text is under 200 runes or `og:type` is video/music, it switches the step list to video and tries `acquireVideo`; on failure it switches back (re-marking `fetch` done, since `renderSteps` drops statuses of steps not in the new list) and either errors (thin) or continues with the page text. A URL that returns a PDF (`web.ErrPDF`, by Content-Type or `%PDF-` magic; size cap 100 MB instead of 10 MB) is saved to the work dir and handed to the PDF flow with steps `fetch → read → extract → summarize → save`.
- PDF (`pdf.go`): `read → extract → summarize → save`. `pdfinfo -enc UTF-8` gives title/author/pages (title falls back to the file or URL name when it is empty, "untitled" or "Microsoft Word - x.docx"; only a `.pdf` extension is stripped so `1706.03762` survives). `pdftotext -enc UTF-8` (no `-layout`, which interleaves two-column pages) writes `pdf.txt`; `formatPDFText` splits on `\f` and prefixes `【第 N 頁】`, and the PDF wording asks the AI to cite `（p.N）`. Under 50 non-space runes per page is treated as scanned (no OCR). Password errors get a readable message (`pdfError`). `Run` reports the kind's step IDs (`StepsFor`) through `Reporter.Steps`, which becomes the `steps` event; `main.js` renders whatever list it gets, labelled by `STEP_LABELS`, so new step IDs need a label there.
- Prompt wording depends on the kind (`internal/ai/wording.go`): `Template.Instructions(kind)`, `Meta.header()` and the chunk prompts say 影片/逐字稿 for video and 文章/文件/內文 for text sources; the "fix homophones" rule is only added for spoken sources. Built-in templates use neutral wording (內容), not 影片; the `article` template (文章重點) is meant for web pages and PDFs. The template is not picked automatically per source.
- Front matter has `type: <kind>`. Spoken sources write `channel`/`duration`/`transcript`; text sources write `author`/`site`/`pages` when known. The full text is attached only for spoken sources (`IncludeTranscript`); web pages and PDFs never get their original text appended.
- Work files go to `<OutputDir>/.work/<videoID>/` and are deleted unless `KeepAudio` is set.
- `transcript.txt` is written before the summary step, so it survives if the AI step fails.
- Non-YouTube sites (Facebook) also go through yt-dlp. The info step prints `id`, `title`, `duration`, `%(channel,uploader|)s`, `extractor_key`; `parseInfo` takes the last three lines, so titles may span lines. For non-YouTube extractors, `cleanTitle` strips the Facebook "views · reactions |" prefix and " | <page>" suffix and shortens it; the YouTube cover embed is skipped. A sixth print, `%(description)j` (one JSON line, `null` if missing), fills `videoInfo.Description`; for non-YouTube sites it goes to `ai.Meta.Description`, which `Meta.header()` adds to every prompt (capped at 2000 runes) as a spelling reference only. YouTube descriptions are not sent.

**External processes** (`internal/procs` + `internal/tools`).
- Always run subprocesses through `procs.Run` with `tools.Env()`. It splits output on `\r` as well as `\n`, so whisper and yt-dlp progress lines arrive live.
- Cancelling kills the whole process tree: a process group with SIGKILL on Unix, `taskkill /T` on Windows. On Windows it also hides the console window.
- `tools.SearchPath()` builds the PATH once. It merges the system PATH, the app's own `BinDir()` and `BinDir()/whisper`, and platform-specific locations (WinGet Links, scoop, `%APPDATA%\npm`, Homebrew). On macOS it also reads the PATH from the user's interactive login shell. This matters because GUI-launched apps don't inherit the shell PATH, and node-based CLIs need `node` on it.

**AI providers** (`internal/ai`). Providers are configured as data: `ai.Defaults()`, overridable as JSON in the settings.
- The prompt is sent on **stdin** by default, not as an argument. This avoids the Windows 32K command-line limit and quoting problems with `.cmd` shims. A provider with `PromptFlag` set gets the prompt as `<PromptFlag> <prompt>` after its `Args` instead; `Run` refuses prompts over 30,000 UTF-16 units on Windows.
- The CLIs run in an empty per-video directory.
- The `gemini` provider runs the **Antigravity CLI** (`agy`), because Gemini CLI was abandoned. The ID and the UI label "Gemini" stay the same. Its docs don't cover plain-text stdin with `-p`, so it uses `PromptFlag: "-p"` with a smaller `MaxChars`/`ChunkChars` (20000/14000). `config.Load` migrates saved settings whose gemini `Command` is still `gemini`.
- Codex args are unverified.
- `Summarize` splits a transcript into chunks when it exceeds the provider's `MaxChars`, then merges the chunk summaries.
- Summary templates (`internal/ai/templates.go`): built-ins plus `.md` files in `AppDir()/templates` (optional `name:`/`description:` front matter, ID `custom:<filename>`). `Template.Instructions()` wraps the body with shared rules that keep output to Markdown that survives Google Docs import (no HTML or Mermaid). Unknown IDs fall back to `study`. The chunk prompts ignore the template; only the single-pass and final-merge prompts use it.
- Obsidian trailer: `wording.rules()` (`tagRule`) asks the AI to end with `短標題：…` and `標籤：#a #b` lines; `Library.prompt()` adds a `相關：[[…]]` line before the tags. `pipeline.buildDoc` strips them with `ai.SplitTrailer` (order-insensitive; `SplitTags` is a wrapper) and writes a YAML front matter (title, type, source, channel, duration, transcript, provider, template, created, aliases, tags). Tags always include `yt-recap` and the site (`youtube`/`facebook`), then the AI's tags, cleaned by `ai.NormalizeTags` to Obsidian's allowed characters and folded through the `synonyms` map (e.g. 開源/開源專案 → 開源工具, Skills → AI-Skill).
- Existing notes (`internal/ai/library.go`): `ai.LoadLibrary(OutputDir)` reads the front-matter tags of the `.md` files in the output folder (top 40, most used first) and asks the AI to reuse them. If the output folder is inside an Obsidian vault (a parent within 6 levels has `.obsidian/`), it also lists up to 50 recent note names plus the vault's `MOC/*.md` index pages; the AI picks 1 index + up to 3 related notes. Only names in those lists survive (`relatedSection`), written as a `## 🔗 相關筆記` section with `[[wikilinks]]`. Outside a vault (e.g. Google Drive) only the tag list is sent. The library goes only into the single-pass/final-merge prompt, not chunk prompts.
- File names: `noteName` uses the AI's short title (4–40 runes) when given, else the video title, after removing hashtags (`#Shorts`), video extensions (`.mp4`) and Obsidian link characters `# ^ [ ] |`, then `fsutil.SafeName`. When the name differs from the video title, the original title goes into `aliases`.

**Settings** (`internal/config`). `settings.json` and `history.json` live under `os.UserConfigDir()/YouTubeStudy`. The app was renamed to YT Recap (`yt-recap`), but this folder and the default output folder `~/YouTube-Study` keep their old names so existing users' settings, templates, and installed tools are still found. Don't rename them without a migration.
- Use `config.Update(fn)` (read-modify-write) from background code.

**Installer** (`internal/installer`, `internal/download`).
- Every download is written to `.part`, verified against its SHA-256, then renamed.
- GitHub SHA-256 values come from the release API's `digest` field. If the API is unavailable, yt-dlp falls back to its `SHA2-256SUMS` file.
- **whisper.cpp's stable `v1.x` releases ship no binaries.** Windows zips only appear on `bNNNN` prereleases, so `githubAsset` scans the 15 most recent releases. Don't switch it back to `releases/latest/download/...`.
- `whisper-cli.exe` must be extracted together with the DLLs in the same folder, into `BinDir()/whisper/`.
- `installer.OptionalTools` (`pdftotext`, i.e. poppler) are shown in the environment check as optional and are not part of "install all". Windows uses `oschwartz10612/poppler-windows` (`Release-*.zip`, matched with `githubAssetMatch`): `Library/bin` is flattened into `BinDir()/poppler/bin` and the zip's top-level `share/poppler` is kept as a tree in `BinDir()/poppler/share/poppler` (`extractTree`), because poppler looks for `../share/poppler` next to its DLLs for CJK CMaps. macOS uses `brew install poppler`.
- On macOS, ffmpeg and whisper are installed only through Homebrew.
- Test seams are package-level vars (`GitHubAPI`, `binDir`, `goos`, `findTool`, `download.Client`). Tests swap them and restore them in `t.Cleanup`.

## Not yet verified (see README "待辦")

- Nothing has been run on real Windows 11 yet.
- Antigravity CLI (`agy`) and Codex haven't produced a real summary.
- The one-click installer hasn't actually downloaded anything.
