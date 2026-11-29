package protocol

import "testing"

func TestFontType(t *testing.T) {
	for _, c := range []struct {
		mime, name, want string
		ok               bool
	}{
		{"application/x-truetype-font", "Arial.ttf", "font/ttf", true},
		{"application/vnd.ms-opentype", "x.OTF", "font/otf", true},
		{"application/octet-stream", "Font.woff2", "font/woff2", true},
		{"font/ttf", "", "font/ttf", true},
		// Whatever a file's tags say, a page or a script is never served.
		{"text/html", "page.html", "", false},
		{"application/javascript", "x.js", "", false},
		{"image/svg+xml", "x.svg", "", false},
		{"text/html", "", "", false},
	} {
		got, ok := FontType(c.mime, c.name)
		if got != c.want || ok != c.ok {
			t.Errorf("FontType(%q, %q) = %q, %v", c.mime, c.name, got, ok)
		}
	}
	if SafeFontType("text/html; charset=utf-8") != "application/octet-stream" || SafeFontType("font/otf") != "font/otf" {
		t.Error("SafeFontType")
	}
}
