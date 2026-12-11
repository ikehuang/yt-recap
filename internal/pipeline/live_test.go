package pipeline

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"yt-recap/internal/config"
)

// 端到端測試：真的下載、轉錄、呼叫 AI CLI。預設略過：
//
//	YTS_LIVE=1 go test ./internal/pipeline -run TestLive -v
//	YTS_LIVE=1 YTS_PROVIDER=gemini YTS_TEMPLATE=article YTS_URL=https://... go test ./internal/pipeline -run TestLive -v
func TestLive(t *testing.T) {
	if os.Getenv("YTS_LIVE") == "" {
		t.Skip("set YTS_LIVE=1 to run the real pipeline")
	}
	url := os.Getenv("YTS_URL")
	if url == "" {
		url = "https://www.youtube.com/watch?v=jNQXAC9IVRw" // 19 秒短片
	}
	s := config.Default()
	s.OutputDir = t.TempDir()
	s.Language = "auto"
	s.UseSubtitles = false // 強制走 Whisper
	if p := os.Getenv("YTS_PROVIDER"); p != "" {
		s.Provider = p
	}
	if tp := os.Getenv("YTS_TEMPLATE"); tp != "" {
		s.Template = tp
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	res, err := Run(ctx, url, s, testReporter{t})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(res.Path)
	t.Logf("saved %s\n%s", res.Path, b)
	if !strings.Contains(string(b), "來源：") {
		t.Error("missing header")
	}
}

type testReporter struct{ t *testing.T }

func (r testReporter) Step(step, status, detail string) { r.t.Logf("[%s] %s %s", step, status, detail) }
func (r testReporter) Progress(float64, string)         {}
func (r testReporter) Log(line string)                  { r.t.Log(line) }
func (r testReporter) SummaryChunk(string)              {}
func (r testReporter) Steps([]string)                   {}
