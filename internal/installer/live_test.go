package installer

import (
	"context"
	"os"
	"testing"
)

// 只向真實 GitHub / gyan.dev 查詢下載網址與校驗碼，不下載執行檔：
//
//	YTS_LIVE=1 go test ./internal/installer -run TestLiveResolve -v
func TestLiveResolve(t *testing.T) {
	if os.Getenv("YTS_LIVE") == "" {
		t.Skip("set YTS_LIVE=1")
	}
	ctx := context.Background()
	for _, c := range []struct {
		repo  string
		names []string
	}{
		{"yt-dlp/yt-dlp", []string{"yt-dlp.exe"}},
		{"yt-dlp/yt-dlp", []string{"yt-dlp_macos"}},
		{"ggml-org/whisper.cpp", []string{"whisper-bin-x64.zip"}},
		{"ggml-org/whisper.cpp", []string{"whisper-bin-win-cpu-arm64.zip"}},
	} {
		a, err := githubAsset(ctx, c.repo, c.names...)
		if err != nil {
			t.Errorf("%s: %v", c.names[0], err)
			continue
		}
		if len(a.SHA256) != 64 {
			t.Errorf("%s: no sha256 (%q)", a.Name, a.SHA256)
		}
		t.Logf("%-32s %-12s %s…", a.Name, a.Tag, a.SHA256[:12])
	}
	a, err := ytDlpLatestFallback(ctx, "yt-dlp.exe")
	if err != nil || len(a.SHA256) != 64 {
		t.Errorf("SHA2-256SUMS fallback: %+v %v", a, err)
	}
	sum, err := fetchText(ctx, FFmpegWinZip+".sha256")
	if err != nil || len(sum) < 64 {
		t.Errorf("ffmpeg sha256: %q %v", sum, err)
	}
}
