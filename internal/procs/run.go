// Package procs 執行外部程式（yt-dlp、ffmpeg、whisper-cli、AI CLI），
// 逐行回報輸出，並在取消時結束整個程序樹。
package procs

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Options 控制一次執行。
type Options struct {
	Dir   string
	Env   []string  // nil = 繼承目前環境
	Stdin io.Reader // 例如 AI 的提示詞
	// OnLine 收到每一行輸出時呼叫；stream 為 "stdout" 或 "stderr"。
	// 以 \n 或 \r 分行，所以 whisper / yt-dlp 的進度列也能即時收到。
	OnLine func(stream, line string)
}

// Result 是執行結果。
type Result struct {
	Stdout string
	Stderr string
}

// Run 執行程式直到結束。ctx 取消時會結束整個程序樹。
func Run(ctx context.Context, name string, args []string, opt Options) (Result, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = opt.Dir
	cmd.Env = opt.Env
	cmd.Stdin = opt.Stdin
	setProcAttr(cmd)
	cmd.Cancel = func() error { return killTree(cmd) }
	cmd.WaitDelay = 5 * time.Second

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return Result{}, err
	}
	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("無法執行 %s：%w", name, err)
	}

	var outBuf, errBuf bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(2)
	go pump(&wg, stdout, &outBuf, "stdout", opt.OnLine)
	go pump(&wg, stderr, &errBuf, "stderr", opt.OnLine)
	wg.Wait()

	err = cmd.Wait()
	res := Result{Stdout: outBuf.String(), Stderr: errBuf.String()}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	if err != nil {
		return res, fmt.Errorf("%s 失敗：%w\n%s", name, err, tail(res.Stderr, 1500))
	}
	return res, nil
}

func pump(wg *sync.WaitGroup, r io.Reader, buf *bytes.Buffer, stream string, onLine func(string, string)) {
	defer wg.Done()
	tee := io.TeeReader(r, buf)
	sc := bufio.NewScanner(tee)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	sc.Split(scanLinesCR)
	for sc.Scan() {
		if onLine != nil {
			if line := strings.TrimRight(sc.Text(), " \t"); line != "" {
				onLine(stream, line)
			}
		}
	}
	// 掃描器出錯時仍要把剩下的內容讀完，避免子程序卡住。
	_, _ = io.Copy(io.Discard, tee)
}

// scanLinesCR 以 \n 或 \r 切行。
func scanLinesCR(data []byte, atEOF bool) (int, []byte, error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
