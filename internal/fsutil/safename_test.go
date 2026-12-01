package fsutil

import "testing"

func TestSafeName(t *testing.T) {
	cases := map[string]string{
		`Go 入門: 什麼是 "goroutine"?`: `Go 入門_ 什麼是 _goroutine__`,
		"結尾有句點...  ":              "結尾有句點",
		"CON":                     "_CON",
		"  ":                      "untitled",
		"a/b\\c|d":                "a_b_c_d",
	}
	for in, want := range cases {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}
