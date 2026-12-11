package installer

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type logReporter struct{ lines []string }

func (l *logReporter) Log(s string)                  { l.lines = append(l.lines, s) }
func (l *logReporter) Progress(string, int64, int64) {}
func sha(b []byte) string                            { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func makeZip(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	zw.Close()
	return buf.Bytes()
}

// fakeEnv 架一個假的 GitHub / gyan 伺服器，並把安裝目標換成暫存資料夾。
type fakeEnv struct {
	files    map[string][]byte // path → 內容
	releases map[string]any    // repo → releases JSON
	apiDown  bool
	bin      string
}

func setup(t *testing.T, osName, arch string) *fakeEnv {
	fe := &fakeEnv{files: map[string][]byte{}, releases: map[string]any{}, bin: t.TempDir()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			if fe.apiDown {
				http.Error(w, "rate limited", http.StatusForbidden)
				return
			}
			repo := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/repos/"), "/releases")
			json.NewEncoder(w).Encode(fe.releases[repo])
			return
		}
		b, ok := fe.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(srv.Close)

	saved := []any{GitHubAPI, GitHubDL, FFmpegWinZip, binDir, goos, goarch, findTool}
	t.Cleanup(func() {
		GitHubAPI, GitHubDL, FFmpegWinZip = saved[0].(string), saved[1].(string), saved[2].(string)
		binDir, goos, goarch = saved[3].(func() string), saved[4].(string), saved[5].(string)
		findTool = saved[6].(func(string) string)
	})
	GitHubAPI, GitHubDL, FFmpegWinZip = srv.URL, srv.URL, srv.URL+"/ffmpeg/ffmpeg-release-essentials.zip"
	binDir = func() string { return fe.bin }
	goos, goarch = osName, arch
	findTool = func(name string) string {
		for _, p := range []string{filepath.Join(fe.bin, name+".exe"), filepath.Join(fe.bin, "whisper", name+".exe"), filepath.Join(fe.bin, "poppler", "bin", name+".exe"), filepath.Join(fe.bin, name)} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
		return ""
	}
	return fe
}

func (fe *fakeEnv) addAsset(repo, tag, name string, body []byte, digest string) {
	fe.files["/dl/"+tag+"/"+name] = body
	rel := map[string]any{"tag_name": tag, "assets": []any{map[string]any{
		"name": name, "browser_download_url": "URL/dl/" + tag + "/" + name, "digest": "sha256:" + digest,
	}}}
	list, _ := fe.releases[repo].([]any)
	fe.releases[repo] = append(list, rel)
}

// browser_download_url 需要完整網址；在 setup 之後補上。
func (fe *fakeEnv) fixURLs() {
	for repo, v := range fe.releases {
		b, _ := json.Marshal(v)
		b = bytes.ReplaceAll(b, []byte(`"URL/`), []byte(`"`+GitHubAPI+`/`))
		var out any
		json.Unmarshal(b, &out)
		fe.releases[repo] = out
	}
}

func listDir(t *testing.T, dir string) []string {
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func TestWhisperWindowsSkipsReleaseWithoutAssets(t *testing.T) {
	fe := setup(t, "windows", "amd64")
	z := makeZip(t, map[string]string{
		"Release/whisper-cli.exe": "exe", "Release/whisper.dll": "dll", "Release/ggml-base.dll": "dll2",
		"Release/sub/extra.txt": "x", "README.md": "readme",
	})
	fe.releases["ggml-org/whisper.cpp"] = []any{map[string]any{"tag_name": "v1.9.6", "assets": []any{}}}
	fe.addAsset("ggml-org/whisper.cpp", "b5907", "whisper-bin-x64.zip", z, sha(z))
	fe.fixURLs()

	p, err := Install(context.Background(), "whisper-cli", &logReporter{})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(fe.bin, "whisper", "whisper-cli.exe"); p != want {
		t.Errorf("path %q want %q", p, want)
	}
	got := strings.Join(listDir(t, fe.bin), ",")
	if got != "whisper/ggml-base.dll,whisper/whisper-cli.exe,whisper/whisper.dll" {
		t.Errorf("files: %s", got)
	}
}

func TestWhisperArm64Preference(t *testing.T) {
	fe := setup(t, "windows", "arm64")
	x64 := makeZip(t, map[string]string{"bin/whisper-cli.exe": "x64"})
	arm := makeZip(t, map[string]string{"bin/whisper-cli.exe": "arm"})
	fe.addAsset("ggml-org/whisper.cpp", "b1", "whisper-bin-x64.zip", x64, sha(x64))
	rel := fe.releases["ggml-org/whisper.cpp"].([]any)[0].(map[string]any)
	fe.files["/dl/b1/whisper-bin-win-cpu-arm64.zip"] = arm
	rel["assets"] = append(rel["assets"].([]any), map[string]any{
		"name": "whisper-bin-win-cpu-arm64.zip", "browser_download_url": "URL/dl/b1/whisper-bin-win-cpu-arm64.zip", "digest": "sha256:" + sha(arm)})
	fe.fixURLs()

	p, err := Install(context.Background(), "whisper-cli", &logReporter{})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "arm" {
		t.Errorf("installed %q, want arm64 build", b)
	}
}

func TestChecksumMismatchInstallsNothing(t *testing.T) {
	fe := setup(t, "windows", "amd64")
	z := makeZip(t, map[string]string{"Release/whisper-cli.exe": "exe"})
	fe.addAsset("ggml-org/whisper.cpp", "b1", "whisper-bin-x64.zip", z, strings.Repeat("0", 64))
	fe.fixURLs()
	_, err := Install(context.Background(), "whisper-cli", &logReporter{})
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("err = %v", err)
	}
	if files := listDir(t, fe.bin); len(files) != 0 {
		t.Errorf("left files: %v", files)
	}
}

func TestFFmpegWindows(t *testing.T) {
	fe := setup(t, "windows", "amd64")
	z := makeZip(t, map[string]string{
		"ffmpeg-9.1-essentials_build/bin/ffmpeg.exe": "ff", "ffmpeg-9.1-essentials_build/bin/ffprobe.exe": "fp",
		"ffmpeg-9.1-essentials_build/bin/ffplay.exe": "fpl", "ffmpeg-9.1-essentials_build/doc/a.html": "doc",
	})
	fe.files["/ffmpeg/ffmpeg-release-essentials.zip"] = z
	fe.files["/ffmpeg/ffmpeg-release-essentials.zip.sha256"] = []byte(sha(z) + "\n")
	if _, err := Install(context.Background(), "ffmpeg", &logReporter{}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(listDir(t, fe.bin), ","); got != "ffmpeg.exe,ffprobe.exe" {
		t.Errorf("files: %s", got)
	}
}

func TestYtDlpFallbackWhenAPIDown(t *testing.T) {
	fe := setup(t, "windows", "amd64")
	fe.apiDown = true
	exe := []byte("yt-dlp binary")
	fe.files["/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe"] = exe
	fe.files["/yt-dlp/yt-dlp/releases/latest/download/SHA2-256SUMS"] = []byte(
		fmt.Sprintf("%s  yt-dlp\n%s  yt-dlp.exe\n", sha([]byte("other")), sha(exe)))
	log := &logReporter{}
	p, err := Install(context.Background(), "yt-dlp", log)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); !bytes.Equal(b, exe) {
		t.Errorf("content %q", b)
	}
	if !strings.Contains(strings.Join(log.lines, "\n"), "GitHub API 失敗") {
		t.Error("fallback not logged")
	}
}

func TestYtDlpMacDownloadWithoutBrew(t *testing.T) {
	fe := setup(t, "darwin", "arm64")
	bin := []byte("mac universal")
	fe.addAsset("yt-dlp/yt-dlp", "2026.11.23", "yt-dlp_macos", bin, sha(bin))
	fe.fixURLs()
	if m := MethodFor("ffmpeg"); m.Kind != "manual" {
		t.Errorf("ffmpeg without brew should be manual, got %+v", m)
	}
	p, err := Install(context.Background(), "yt-dlp", &logReporter{})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if filepath.Base(p) != "yt-dlp" || st.Mode()&0o111 == 0 {
		t.Errorf("path %s mode %v", p, st.Mode())
	}
	if _, err := Install(context.Background(), "whisper-cli", &logReporter{}); err == nil || !strings.Contains(err.Error(), "Homebrew") {
		t.Errorf("whisper without brew: %v", err)
	}
}

func TestExtractFlattensAndBlocksTraversal(t *testing.T) {
	dir := t.TempDir()
	zp := filepath.Join(dir, "a.zip")
	os.WriteFile(zp, makeZip(t, map[string]string{"../../evil.exe": "x", "a/b/ok.dll": "y"}), 0o644)
	dst := filepath.Join(dir, "out")
	n, err := extract(zp, dst, func(string) bool { return true })
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if got := strings.Join(listDir(t, dir), ","); got != "a.zip,out/evil.exe,out/ok.dll" {
		t.Errorf("files: %s", got)
	}
}

func TestPopplerWindows(t *testing.T) {
	fe := setup(t, "windows", "amd64")
	z := makeZip(t, map[string]string{
		"poppler-26.09.0/Library/bin/pdftotext.exe": "pt", "poppler-26.09.0/Library/bin/pdfinfo.exe": "pi",
		"poppler-26.09.0/Library/bin/poppler.dll": "dll", "poppler-26.09.0/Library/include/poppler.h": "h",
		"poppler-26.09.0/share/poppler/cMap/Adobe-CNS1/UniCNS-UTF16-H": "cmap",
		"poppler-26.09.0/share/poppler/../evil.txt":                    "x",
		"poppler-26.09.0/Library/share/doc/readme":                     "doc",
	})
	fe.releases["oschwartz10612/poppler-windows"] = []any{map[string]any{"tag_name": "v26.10.0-0", "draft": true, "assets": []any{}}}
	fe.addAsset("oschwartz10612/poppler-windows", "v26.09.0-0", "Release-26.09.0-0.zip", z, sha(z))
	fe.fixURLs()

	p, err := Install(context.Background(), "pdftotext", &logReporter{})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(fe.bin, "poppler", "bin", "pdftotext.exe"); p != want {
		t.Errorf("path %q want %q", p, want)
	}
	got := strings.Join(listDir(t, fe.bin), ",")
	want := "poppler/bin/pdfinfo.exe,poppler/bin/pdftotext.exe,poppler/bin/poppler.dll,poppler/share/poppler/cMap/Adobe-CNS1/UniCNS-UTF16-H"
	if got != want {
		t.Errorf("files:\n%s\nwant\n%s", got, want)
	}
	if m := MethodFor("pdftotext"); m.Kind != "download" || !strings.Contains(m.Detail, "poppler-windows") {
		t.Errorf("method: %+v", m)
	}
}
