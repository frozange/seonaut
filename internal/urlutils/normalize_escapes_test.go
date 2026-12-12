package urlutils_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/antchfx/htmlquery"
	"github.com/stjudewashere/seonaut/internal/urlutils"
)

// Lower- and upper-case escapes of the same path must give the same URL, as
// csm-research.com links its Japanese pages with both spellings (2026-12-12).
func TestNormalizeEscapesCase(t *testing.T) {
	table := []struct{ in, want string }{
		{"https://example.com/ja/%e4%ba%8c%e8%bc%aa/", "https://example.com/ja/%E4%BA%8C%E8%BC%AA/"},
		{"https://example.com/ja/%E4%BA%8C%E8%BC%AA/", "https://example.com/ja/%E4%BA%8C%E8%BC%AA/"},
		{"https://example.com/ja/二輪/", "https://example.com/ja/%E4%BA%8C%E8%BC%AA/"},
		// An escaped slash is not a case difference: it must survive.
		{"https://example.com/a%2fb/", "https://example.com/a%2fb/"},
		{"https://example.com/plain/", "https://example.com/plain/"},
	}
	for _, c := range table {
		u, err := url.Parse(c.in)
		if err != nil {
			t.Fatal(err)
		}
		urlutils.NormalizeEscapes(u)
		if got := u.String(); got != c.want {
			t.Errorf("NormalizeEscapes(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestAbsoluteURLNormalizesEscapes(t *testing.T) {
	base, _ := url.Parse("https://example.com/ja/")
	doc, err := htmlquery.Parse(strings.NewReader(`<html><head></head><body></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := urlutils.AbsoluteURL("/ja/%e4%ba%8c/", doc, base)
	b, _ := urlutils.AbsoluteURL("https://example.com/ja/%E4%BA%8C/", doc, base)
	if a.String() != b.String() {
		t.Errorf("same page, two URLs: %q and %q", a, b)
	}
}
