package vtt

import "testing"

func TestToText(t *testing.T) {
	src := "WEBVTT\nKind: captions\nLanguage: zh-TW\n\n1\n00:00:01.000 --> 00:00:03.000\n大家好<c> 歡迎</c>\n\n00:00:03.000 --> 00:00:05.000 align:start\n大家好 歡迎\n今天談 Go &amp; Wails\n\nNOTE 這是註解\n不該出現\n\n00:00:05.000 --> 00:00:06.000\n謝謝\n"
	want := "大家好 歡迎\n今天談 Go & Wails\n謝謝"
	if got := ToText(src); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}
