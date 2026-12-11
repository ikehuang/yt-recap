package source

import (
	"path/filepath"
	"testing"
)

func TestDetect(t *testing.T) {
	cases := []struct {
		in   string
		want Kind
	}{
		{"https://www.youtube.com/watch?v=abc", Video},
		{"youtu.be/abc", Video},
		{"https://www.facebook.com/watch/?v=1", Video},
		{"https://m.youtube.com/watch?v=abc", Video},
		{"https://fb.watch/abc/", Video},
		{"https://vimeo.com/123", Video},
		{"https://notyoutube.com/a", Web},
		{"https://www.ithome.com.tw/news/123", Web},
		{"HTTP://example.com/a", Web},
		{"/Users/me/Music/講座.MP3", Media},
		{"~/Downloads/會議錄影.mp4", Media},
		{`C:\Users\me\Videos\課程.mkv`, Media},
		{`\\nas\share\a.m4a`, Media},
		{"/Users/me/文件.PDF", PDF},
		{"/Users/me/簡報.pptx", Unsupported},
		{"/Users/me/沒有副檔名", Unsupported},
	}
	for _, c := range cases {
		if got := Detect(Clean(c.in)); got != c.want {
			t.Errorf("Detect(%q) = %q，想要 %q", c.in, got, c.want)
		}
	}
}

func TestClean(t *testing.T) {
	cases := map[string]string{
		`  "C:\Users\me\a b.mp3"  `:             `C:\Users\me\a b.mp3`,
		"'/tmp/a b.mp3'":                        "/tmp/a b.mp3",
		"file:///Users/me/a%20b.mp3":            filepath.FromSlash("/Users/me/a b.mp3"),
		"file:///C:/Users/me/a.mp3":             filepath.FromSlash("C:/Users/me/a.mp3"),
		" https://www.youtube.com/watch?v=abc ": "https://www.youtube.com/watch?v=abc",
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q，想要 %q", in, got, want)
		}
	}
}
