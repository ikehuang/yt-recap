package ai

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// 實際呼叫本機已登入的 AI CLI。預設略過；要跑請設 YTS_LIVE=1：
//
//	YTS_LIVE=1 go test ./internal/ai -run TestLive -v
func TestLive(t *testing.T) {
	if os.Getenv("YTS_LIVE") == "" {
		t.Skip("set YTS_LIVE=1 to call real CLIs")
	}
	for _, st := range Check(Defaults()) {
		t.Run(st.ID, func(t *testing.T) {
			if !st.Available {
				t.Skipf("%s not installed", st.Command)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			out, err := Run(ctx, st.Provider, "這是連線測試。只回覆兩個英文字母：OK", t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s → %q", st.Path, out)
			if !strings.Contains(strings.ToUpper(out), "OK") {
				t.Errorf("unexpected output: %q", out)
			}
		})
	}
}
