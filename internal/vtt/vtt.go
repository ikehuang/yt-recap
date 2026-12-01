// Package vtt 把 YouTube 的 WebVTT 字幕轉成純文字。
package vtt

import (
	"regexp"
	"strings"
)

var (
	timeLine = regexp.MustCompile(`-->`)
	tags     = regexp.MustCompile(`<[^>]+>`)
	cueID    = regexp.MustCompile(`^\d+$`)
)

// ToText 去掉標頭、時間碼、標籤與連續重複行。
func ToText(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	var out []string
	prev := ""
	inNote := false
	for i, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
			inNote = false
			continue
		case i == 0 && strings.HasPrefix(line, "WEBVTT"):
			continue
		case strings.HasPrefix(line, "NOTE"), strings.HasPrefix(line, "STYLE"), strings.HasPrefix(line, "REGION"):
			inNote = true
			continue
		case inNote,
			strings.HasPrefix(line, "Kind:"), strings.HasPrefix(line, "Language:"),
			timeLine.MatchString(line), cueID.MatchString(line):
			continue
		}
		text := strings.TrimSpace(htmlUnescape(tags.ReplaceAllString(line, "")))
		if text == "" || text == prev {
			continue
		}
		out = append(out, text)
		prev = text
	}
	return strings.Join(out, "\n")
}

var unescaper = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&nbsp;", " ")

func htmlUnescape(s string) string { return unescaper.Replace(s) }
