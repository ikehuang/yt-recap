# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

A Wails v2 desktop app (Go backend + vanilla JS/Vite frontend) that turns a YouTube URL into Traditional Chinese (Taiwan) study notes: yt-dlp → subtitles or ffmpeg + whisper-cli → a local AI CLI → `.md` on disk → optional Google Doc in Drive. It replaces an earlier Claude Artifact version and must run on macOS and Windows 11 without Claude Desktop. UI strings, comments, and user-facing errors are written in Traditional Chinese; keep that convention.

## Commands

```bash
wails dev                                   # hot-reload dev app; frontend also served at http://localhost:34115
wails build                                 # macOS .app → build/bin/
wails build -platform windows/amd64 -skipbindings   # cross-compile Windows exe from macOS
GOOS=windows GOARCH=arm64 go build -o /dev/null .   # quick Windows ARM64 compile check
go vet ./... && gofmt -l .
go test ./internal/...                      # unit tests (no network, no external tools)
go test ./internal/gdrive -run TestLogin -v # single test
```

Live tests are skipped unless `YTS_LIVE=1`. They call real services and tools:
- `go test ./internal/ai -run TestLive -v` calls each installed, logged-in AI CLI.
- `go test ./internal/pipeline -run TestLive -v` runs the full pipeline on a 19 s video. Override with `YTS_URL` and `YTS_PROVIDER`.
- `go test ./internal/installer -run TestLiveResolve -v` queries the real GitHub and gyan.dev URLs and checksums. It does not download anything.

`frontend/wailsjs/` is generated from the exported methods on the bound Go structs. After changing a bound method's signature or a struct used across the bridge, run `wails build` or `wails dev` to regenerate it.

## Architecture

**Go ↔ frontend bridge.** `main.go` binds a single `*App`. Its exported methods are split across `app.go` (settings, environment check, processing queue, model download), `drive.go` (Google login and the uploader) and `install.go` (tool installs). Long-running work happens in goroutines and reports progress through `wruntime.EventsEmit` events, which `frontend/src/main.js` subscribes to with `EventsOn`:
- Processing: `job-start`, `step`, `progress`, `summary`, `log`, `job-done`, `job-error`, `queue-done`.
- Model download: `model-progress`, `model-done`.
- Installs: `install-log`, `install-progress`, `install-done`, `install-finished`.

Only one queue, one install, and one login can run at a time. Each is guarded by a mutex plus a stored `context.CancelFunc`.

**Pipeline** (`internal/pipeline`). `Run(ctx, url, settings, Reporter, Uploader)` executes these steps in order: `info → subtitles → download → convert → transcribe → summarize → save → drive`. The step IDs must match `STEPS` in `main.js`.
- Work files go to `<OutputDir>/.work/<videoID>/` and are deleted unless `KeepAudio` is set.
- `transcript.txt` is written before the summary step, so it survives if the AI step fails.
- A Drive failure is recorded in `Result.DriveError` and does not fail the job.

**External processes** (`internal/procs` + `internal/tools`).
- Always run subprocesses through `procs.Run` with `tools.Env()`. It splits output on `\r` as well as `\n`, so whisper and yt-dlp progress lines arrive live.
- Cancelling kills the whole process tree: a process group with SIGKILL on Unix, `taskkill /T` on Windows. On Windows it also hides the console window.
- `tools.SearchPath()` builds the PATH once. It merges the system PATH, the app's own `BinDir()` and `BinDir()/whisper`, and platform-specific locations (WinGet Links, scoop, `%APPDATA%\npm`, Homebrew). On macOS it also reads the PATH from the user's interactive login shell. This matters because GUI-launched apps don't inherit the shell PATH, and node-based CLIs need `node` on it.

**AI providers** (`internal/ai`). Providers are configured as data: `ai.Defaults()`, overridable as JSON in the settings.
- The prompt is always sent on **stdin**, never as an argument. This avoids the Windows 32K command-line limit and quoting problems with `.cmd` shims.
- The CLIs run in an empty per-video directory.
- Gemini needs `--skip-trust` to run headless.
- Codex args are unverified.
- `Summarize` splits a transcript into chunks when it exceeds the provider's `MaxChars`, then merges the chunk summaries.
- Summary templates (`internal/ai/templates.go`): built-ins plus `.md` files in `AppDir()/templates` (optional `name:`/`description:` front matter, ID `custom:<filename>`). `Template.Instructions()` wraps the body with shared rules that keep output to Markdown that survives Google Docs import (no HTML or Mermaid). Unknown IDs fall back to `study`. The chunk prompts ignore the template; only the single-pass and final-merge prompts use it.

**Settings** (`internal/config`). `settings.json` and `history.json` live under `os.UserConfigDir()/YouTubeStudy`.
- Use `config.Update(fn)` (read-modify-write) from background code.
- `App.SaveSettings` deliberately keeps the Drive client ID/secret and the folder ID that are on disk, so the settings form can't overwrite them. It clears the folder ID when the folder name changes.

**Google Drive** (`internal/gdrive`). Uses plain REST plus `golang.org/x/oauth2`, not google-api-go-client.
- Scope is `drive.file` only, so the app sees only files it created. It creates its own `Study` folder at the root and cannot reuse one the user made by hand.
- Login uses a loopback redirect on `127.0.0.1:<random port>` with PKCE and a `state` check.
- Tokens are stored in the OS keyring via go-keyring. Keep the stored JSON small: Windows Credential Manager caps entries at 2560 bytes.
- The OAuth client comes from the user (an imported `client_secret.json`) or from ldflags `-X youtube-study/internal/gdrive.DefaultClientID=… -X …DefaultClientSecret=…`.
- Uploads go as multipart `text/markdown` and are converted to a Google Doc. On HTTP 400 the upload is retried as `text/plain`.

**Installer** (`internal/installer`, `internal/download`).
- Every download is written to `.part`, verified against its SHA-256, then renamed.
- GitHub SHA-256 values come from the release API's `digest` field. If the API is unavailable, yt-dlp falls back to its `SHA2-256SUMS` file.
- **whisper.cpp's stable `v1.x` releases ship no binaries.** Windows zips only appear on `bNNNN` prereleases, so `githubAsset` scans the 15 most recent releases. Don't switch it back to `releases/latest/download/...`.
- `whisper-cli.exe` must be extracted together with the DLLs in the same folder, into `BinDir()/whisper/`.
- On macOS, ffmpeg and whisper are installed only through Homebrew.
- Test seams are package-level vars (`GitHubAPI`, `binDir`, `goos`, `findTool`, `download.Client`, `gdrive.kr`). Tests swap them and restore them in `t.Cleanup`.

## Not yet verified (see README "待辦")

- Nothing has been run on real Windows 11 yet.
- Google Drive hasn't been tested against a real account. Its tests use mock servers only.
- Gemini and Codex haven't produced a real summary.
- The one-click installer hasn't actually downloaded anything.
