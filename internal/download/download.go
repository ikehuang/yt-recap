// Package download 下載檔案：先寫 .part，驗證 SHA-256 後才改名，避免半成品或被竄改的檔案被使用。
package download

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Client 可在測試時替換。
var Client = http.DefaultClient

// File 下載 url 到 dst。wantSHA256 不是空字串時會驗證，不符就刪除並回傳錯誤。
func File(ctx context.Context, url, dst, wantSHA256 string, onProgress func(done, total int64)) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下載失敗：HTTP %d（%s）", resp.StatusCode, url)
	}

	part := dst + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	h := sha256.New()
	pw := &progressWriter{total: resp.ContentLength, cb: onProgress}
	_, err = io.Copy(io.MultiWriter(f, h, pw), resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	if pw.cb != nil && pw.last != pw.done {
		pw.cb(pw.done, pw.total)
	}
	if want := strings.ToLower(strings.TrimSpace(wantSHA256)); want != "" {
		if got := hex.EncodeToString(h.Sum(nil)); got != want {
			os.Remove(part)
			return fmt.Errorf("檔案校驗失敗（SHA-256 不符），已刪除：%s", filepath.Base(dst))
		}
	}
	_ = os.Remove(dst) // Windows 的 Rename 不會覆蓋既有檔案
	return os.Rename(part, dst)
}

type progressWriter struct {
	done, total, last int64
	cb                func(done, total int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if p.cb != nil && p.done-p.last > 2<<20 {
		p.last = p.done
		p.cb(p.done, p.total)
	}
	return len(b), nil
}
