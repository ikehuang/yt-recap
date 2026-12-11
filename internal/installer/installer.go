// Package installer 一鍵安裝 yt-dlp、ffmpeg、whisper-cli 到 app 自己的資料夾（tools.BinDir），
// 不依賴 winget，也不需要系統管理員權限。
//
//	Windows：全部直接下載官方／常用建置（GitHub、gyan.dev），驗證 SHA-256 後解壓。
//	macOS  ：有 Homebrew 就用 brew；沒有的話 yt-dlp 直接下載，ffmpeg / whisper 提示安裝 Homebrew。
//
// 用 Go 下載的檔案不會帶「來自網路」標記，所以 Windows SmartScreen / macOS Gatekeeper 不會攔截。
package installer

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"yt-recap/internal/download"
	"yt-recap/internal/procs"
	"yt-recap/internal/tools"
)

// 下載來源（測試時可替換）。
var (
	GitHubAPI    = "https://api.github.com"
	GitHubDL     = "https://github.com"
	FFmpegWinZip = "https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip"
	binDir       = tools.BinDir
	goos, goarch = runtime.GOOS, runtime.GOARCH
	findTool     = func(name string) string { return tools.Find(name, "") }
)

// Tools 是處理影片必備的工具（「一鍵安裝缺少的工具」只裝這些）。
var Tools = []string{"yt-dlp", "ffmpeg", "whisper-cli"}

// OptionalTools 是只有部分來源需要的工具：pdftotext（poppler）只在處理 PDF 時用到。
var OptionalTools = []string{"pdftotext"}

// Reporter 回報安裝進度。
type Reporter interface {
	Log(line string)
	Progress(tool string, done, total int64)
}

// Method 說明某個工具在這台電腦會怎麼安裝（給環境檢查頁顯示）。
type Method struct {
	Kind   string `json:"kind"`   // download / brew / manual
	Detail string `json:"detail"` // 顯示用說明
}

// MethodFor 回傳安裝方式。
func MethodFor(tool string) Method {
	switch goos {
	case "windows":
		src := map[string]string{
			"yt-dlp":      "github.com/yt-dlp/yt-dlp",
			"ffmpeg":      "gyan.dev（release essentials，約 120 MB）",
			"whisper-cli": "github.com/ggml-org/whisper.cpp（CPU 版）",
			"pdftotext":   "github.com/oschwartz10612/poppler-windows（約 45 MB）",
		}[tool]
		return Method{Kind: "download", Detail: "自動下載：" + src}
	case "darwin":
		if findTool("brew") != "" {
			f := map[string]string{"yt-dlp": "yt-dlp", "ffmpeg": "ffmpeg", "whisper-cli": "whisper-cpp", "pdftotext": "poppler"}[tool]
			return Method{Kind: "brew", Detail: "brew install " + f}
		}
		if tool == "yt-dlp" {
			return Method{Kind: "download", Detail: "自動下載：github.com/yt-dlp/yt-dlp"}
		}
		return Method{Kind: "manual", Detail: "需要先安裝 Homebrew（https://brew.sh），再按「重新檢查」"}
	}
	return Method{Kind: "manual", Detail: "請用系統套件管理員安裝 " + tool}
}

// Install 安裝一個工具，回傳安裝後的路徑。
func Install(ctx context.Context, tool string, r Reporter) (string, error) {
	m := MethodFor(tool)
	var err error
	switch {
	case m.Kind == "manual":
		return "", errors.New(m.Detail)
	case m.Kind == "brew":
		err = brew(ctx, r, "install", m.Detail[len("brew install "):])
	case tool == "yt-dlp":
		err = installYtDlp(ctx, r)
	case tool == "ffmpeg":
		err = installFFmpegWindows(ctx, r)
	case tool == "whisper-cli":
		err = installWhisperWindows(ctx, r)
	case tool == "pdftotext":
		err = installPopplerWindows(ctx, r)
	default:
		err = fmt.Errorf("不支援的工具：%s", tool)
	}
	if err != nil {
		return "", err
	}
	p := findTool(tool)
	if p == "" {
		return "", fmt.Errorf("%s 安裝完成，但找不到執行檔", tool)
	}
	r.Log(fmt.Sprintf("✓ %s → %s", tool, p))
	return p, nil
}

// UpdateYtDlp 更新 yt-dlp（YouTube 常改版，下載失敗時第一個該做的事）。
func UpdateYtDlp(ctx context.Context, r Reporter) error {
	p := findTool("yt-dlp")
	switch {
	case p == "":
		_, err := Install(ctx, "yt-dlp", r)
		return err
	case strings.HasPrefix(p, binDir()):
		return installYtDlp(ctx, r) // 自己下載的 → 重新下載最新版（有校驗）
	case isBrew(p):
		return brew(ctx, r, "upgrade", "yt-dlp")
	default:
		r.Log("$ yt-dlp -U")
		_, err := procs.Run(ctx, p, []string{"-U"}, procs.Options{Env: tools.Env(),
			OnLine: func(_, l string) { r.Log(l) }})
		return err
	}
}

// ---------- yt-dlp ----------

func installYtDlp(ctx context.Context, r Reporter) error {
	asset, dst := "yt-dlp_macos", filepath.Join(binDir(), "yt-dlp")
	if goos == "windows" {
		asset, dst = "yt-dlp.exe", filepath.Join(binDir(), "yt-dlp.exe")
		if goarch == "arm64" {
			asset = "yt-dlp_arm64.exe"
		}
	}
	a, err := githubAsset(ctx, "yt-dlp/yt-dlp", asset)
	if err != nil {
		// API 被限流時，改用 latest 網址 + 官方 SHA2-256SUMS
		r.Log("GitHub API 失敗，改用 latest 下載：" + err.Error())
		if a, err = ytDlpLatestFallback(ctx, asset); err != nil {
			return err
		}
	}
	r.Log(fmt.Sprintf("下載 yt-dlp %s（%s）", a.Tag, a.Name))
	if err := download.File(ctx, a.URL, dst, a.SHA256, progress(r, "yt-dlp")); err != nil {
		return err
	}
	return os.Chmod(dst, 0o755)
}

func ytDlpLatestFallback(ctx context.Context, asset string) (Asset, error) {
	base := GitHubDL + "/yt-dlp/yt-dlp/releases/latest/download/"
	sums, err := fetchText(ctx, base+"SHA2-256SUMS")
	if err != nil {
		return Asset{}, err
	}
	for _, line := range strings.Split(sums, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[1] == asset {
			return Asset{Name: asset, URL: base + asset, SHA256: f[0], Tag: "latest"}, nil
		}
	}
	return Asset{}, fmt.Errorf("SHA2-256SUMS 裡找不到 %s", asset)
}

// ---------- ffmpeg（Windows）----------

func installFFmpegWindows(ctx context.Context, r Reporter) error {
	sum, err := fetchText(ctx, FFmpegWinZip+".sha256")
	if err != nil {
		return fmt.Errorf("無法取得 ffmpeg 校驗碼：%w", err)
	}
	sum = strings.Fields(sum + " ")[0]
	zipPath := filepath.Join(binDir(), ".download", "ffmpeg.zip")
	r.Log("下載 ffmpeg（gyan.dev release essentials）")
	if err := download.File(ctx, FFmpegWinZip, zipPath, sum, progress(r, "ffmpeg")); err != nil {
		return err
	}
	defer os.Remove(zipPath)
	r.Log("解壓 ffmpeg.exe")
	n, err := extract(zipPath, binDir(), func(name string) bool {
		return strings.EqualFold(filepath.Base(filepath.Dir(name)), "bin") &&
			(strings.EqualFold(filepath.Base(name), "ffmpeg.exe") || strings.EqualFold(filepath.Base(name), "ffprobe.exe"))
	})
	if err == nil && n == 0 {
		err = errors.New("zip 裡找不到 bin/ffmpeg.exe")
	}
	return err
}

// ---------- whisper-cli（Windows）----------

func installWhisperWindows(ctx context.Context, r Reporter) error {
	names := []string{"whisper-bin-x64.zip"}
	if goarch == "arm64" {
		names = []string{"whisper-bin-win-cpu-arm64.zip", "whisper-bin-x64.zip"}
	}
	// 注意：whisper.cpp 的正式版（v1.x）不附執行檔，zip 放在 bNNNN 預發布版，所以要掃最近幾個 release。
	a, err := githubAsset(ctx, "ggml-org/whisper.cpp", names...)
	if err != nil {
		return err
	}
	zipPath := filepath.Join(binDir(), ".download", a.Name)
	r.Log(fmt.Sprintf("下載 whisper.cpp %s（%s）", a.Tag, a.Name))
	if err := download.File(ctx, a.URL, zipPath, a.SHA256, progress(r, "whisper-cli")); err != nil {
		return err
	}
	defer os.Remove(zipPath)

	// whisper-cli.exe 需要同資料夾的 DLL（whisper.dll、ggml*.dll、SDL2.dll），整個資料夾一起解壓。
	dir, err := zipDirOf(zipPath, "whisper-cli.exe")
	if err != nil {
		return err
	}
	dst := filepath.Join(binDir(), "whisper")
	_ = os.RemoveAll(dst)
	r.Log("解壓 whisper-cli.exe 與相關 DLL")
	_, err = extract(zipPath, dst, func(name string) bool {
		return filepath.ToSlash(filepath.Dir(name)) == dir && !strings.HasSuffix(name, "/")
	})
	return err
}

// ---------- poppler（Windows，pdftotext / pdfinfo）----------

// installPopplerWindows 安裝 poppler-windows 到 BinDir()/poppler：
//
//	bin/            pdftotext.exe、pdfinfo.exe 與所需 DLL（zip 的 Library/bin）
//	share/poppler/  CMap 等字元對應資料（zip 根目錄的 share/poppler）；poppler 會找 exe 旁的 ../share/poppler，
//	                沒有它的話，沒有內嵌對應表的中日韓 PDF 會擷取出亂碼或空白。
func installPopplerWindows(ctx context.Context, r Reporter) error {
	a, err := githubAssetMatch(ctx, "oschwartz10612/poppler-windows", func(name string) bool {
		return strings.HasPrefix(name, "Release-") && strings.HasSuffix(name, ".zip")
	})
	if err != nil {
		return err
	}
	zipPath := filepath.Join(binDir(), ".download", a.Name)
	r.Log(fmt.Sprintf("下載 poppler %s（%s）", a.Tag, a.Name))
	if err := download.File(ctx, a.URL, zipPath, a.SHA256, progress(r, "pdftotext")); err != nil {
		return err
	}
	defer os.Remove(zipPath)

	bin, err := zipDirOf(zipPath, "pdftotext.exe") // 例如 poppler-26.09.0/Library/bin
	if err != nil {
		return err
	}
	top := strings.SplitN(bin, "/", 2)[0] // poppler-26.09.0
	dst := filepath.Join(binDir(), "poppler")
	_ = os.RemoveAll(dst)
	r.Log("解壓 pdftotext.exe、pdfinfo.exe 與相關 DLL")
	if _, err := extract(zipPath, filepath.Join(dst, "bin"), func(name string) bool {
		return filepath.ToSlash(filepath.Dir(name)) == bin
	}); err != nil {
		return err
	}
	r.Log("解壓字元對應資料（share/poppler）")
	_, err = extractTree(zipPath, top+"/share/poppler/", filepath.Join(dst, "share", "poppler"))
	return err
}

// ---------- GitHub ----------

// Asset 是一個可下載的 release 檔案。
type Asset struct {
	Name, URL, SHA256, Tag string
}

// githubAsset 從最近的 release（含預發布）找第一個符合名稱的檔案；names 依偏好排序。
func githubAsset(ctx context.Context, repo string, names ...string) (Asset, error) {
	for i, want := range names {
		a, err := githubAssetMatch(ctx, repo, func(name string) bool { return name == want })
		if err == nil || i == len(names)-1 || !errors.Is(err, errNoAsset) {
			if errors.Is(err, errNoAsset) {
				err = fmt.Errorf("%s 最近的 release 都沒有 %s", repo, strings.Join(names, " / "))
			}
			return a, err
		}
	}
	return Asset{}, errors.New("沒有指定檔名")
}

var errNoAsset = errors.New("找不到符合的檔案")

// githubAssetMatch 從最近的 release（含預發布、由新到舊）找第一個檔名符合 match 的檔案。
func githubAssetMatch(ctx context.Context, repo string, match func(name string) bool) (Asset, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, GitHubAPI+"/repos/"+repo+"/releases?per_page=15", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "yt-recap")
	resp, err := download.Client.Do(req)
	if err != nil {
		return Asset{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Asset{}, fmt.Errorf("GitHub API HTTP %d（可能暫時被限流，請稍後再試）", resp.StatusCode)
	}
	var releases []struct {
		Tag    string `json:"tag_name"`
		Draft  bool   `json:"draft"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return Asset{}, err
	}
	for _, rel := range releases {
		if rel.Draft {
			continue
		}
		for _, a := range rel.Assets {
			if match(a.Name) {
				return Asset{Name: a.Name, URL: a.URL, SHA256: strings.TrimPrefix(a.Digest, "sha256:"), Tag: rel.Tag}, nil
			}
		}
	}
	return Asset{}, fmt.Errorf("%s：%w", repo, errNoAsset)
}

func fetchText(ctx context.Context, url string) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := download.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d（%s）", resp.StatusCode, url)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return string(b), err
}

// ---------- zip ----------

// zipDirOf 回傳 zip 裡 file 所在的資料夾（用 / 分隔，根目錄為 "."）。
func zipDirOf(zipPath, file string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.EqualFold(filepath.Base(f.Name), file) {
			return filepath.ToSlash(filepath.Dir(f.Name)), nil
		}
	}
	return "", fmt.Errorf("zip 裡找不到 %s", file)
}

// extract 把符合 keep 的檔案「攤平」解壓到 dst（只取檔名，不會寫到 dst 以外）。
func extract(zipPath, dst string, keep func(name string) bool) (int, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, err
	}
	n := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !keep(f.Name) {
			continue
		}
		base := filepath.Base(filepath.FromSlash(f.Name))
		if base == "." || base == ".." || strings.ContainsAny(base, `/\`) {
			continue
		}
		if err := writeZipFile(f, filepath.Join(dst, base)); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// extractTree 把 zip 裡 prefix（以 / 結尾）底下的檔案依原本的子資料夾結構解壓到 dst。
// 路徑含 .. 或絕對路徑的項目會略過，不會寫到 dst 以外。
func extractTree(zipPath, prefix, dst string) (int, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	n := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.HasPrefix(f.Name, prefix) {
			continue
		}
		rel := strings.TrimPrefix(f.Name, prefix)
		if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, `\`) || strings.Contains("/"+rel+"/", "/../") {
			continue
		}
		path := filepath.Join(dst, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return n, err
		}
		if err := writeZipFile(f, path); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func writeZipFile(f *zip.File, path string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	tmp := path + ".part"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, rc)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	_ = os.Remove(path)
	return os.Rename(tmp, path)
}

// ---------- Homebrew ----------

func brew(ctx context.Context, r Reporter, args ...string) error {
	b := findTool("brew")
	if b == "" {
		return errors.New("找不到 Homebrew（https://brew.sh）")
	}
	r.Log("$ brew " + strings.Join(args, " "))
	r.Progress(args[len(args)-1], -1, -1)
	env := append(tools.Env(), "HOMEBREW_NO_ENV_HINTS=1", "HOMEBREW_NO_INSTALL_CLEANUP=1")
	_, err := procs.Run(ctx, b, args, procs.Options{Env: env, OnLine: func(_, l string) { r.Log(l) }})
	return err
}

func isBrew(p string) bool {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	return strings.Contains(p, "/Cellar/") || strings.Contains(p, "/homebrew/")
}

func progress(r Reporter, tool string) func(done, total int64) {
	return func(done, total int64) { r.Progress(tool, done, total) }
}
