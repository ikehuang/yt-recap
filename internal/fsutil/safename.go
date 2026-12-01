// Package fsutil 提供跨平台安全檔名。
package fsutil

import (
	"strings"
	"unicode/utf8"
)

var reserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// SafeName 把影片標題轉成 Windows / macOS 都能用的檔名（不含副檔名）。
func SafeName(title string) string {
	var b strings.Builder
	for _, r := range title {
		switch {
		case r < 32, strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	s := strings.Join(strings.Fields(b.String()), " ")
	// 限制長度（以位元組計，留空間給副檔名）
	for len(s) > 180 {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	s = strings.TrimRight(s, ". ") // Windows 不允許結尾句點或空白
	if s == "" {
		s = "untitled"
	}
	if reserved[strings.ToUpper(strings.SplitN(s, ".", 2)[0])] {
		s = "_" + s
	}
	return s
}
