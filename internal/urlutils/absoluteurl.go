package urlutils

import (
	"errors"
	"net/url"
	"strings"

	"github.com/antchfx/htmlquery"
	"golang.org/x/net/html"
)

// Return an absolute URL removing the URL fragment and taking into account
// the document's base tag if it exists. Absolute URLs are created taking into account
// the currentURL which should be absolute.
func AbsoluteURL(urlStr string, n *html.Node, currentURL *url.URL) (*url.URL, error) {
	if n == nil {
		return nil, errors.New("urlutils: empty node")
	}

	if currentURL == nil {
		return nil, errors.New("urlutils: empty url")
	}

	u, err := url.Parse(strings.TrimSpace(urlStr))
	if err != nil {
		return nil, err
	}

	if !u.IsAbs() {
		base, err := htmlBase(n, currentURL)
		if err != nil {
			u = currentURL.ResolveReference(u)
		} else {
			u = base.JoinPath(u.Path)
		}
	}

	u.Fragment = ""
	if u.Path == "" {
		u.Path = "/"
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("protocol not supported")
	}

	NormalizeEscapes(u)

	return u, nil
}

// NormalizeEscapes rewrites the percent-encoding of the URL path in upper case
// (RFC 3986 section 6.2.2.1), so "/ja/%e4%ba%8c/" and "/ja/%E4%BA%8C/", which
// name the same resource, become the same string. Without it a site that links
// a page with both spellings is crawled twice, and each copy is reported as
// duplicated content and as an hreflang page missing its self reference.
// Only the case of the escapes changes: a path whose raw form differs from the
// default encoding in any other way (an escaped "/" for instance) is kept.
func NormalizeEscapes(u *url.URL) {
	if u == nil || u.RawPath == "" {
		return
	}

	raw := u.RawPath
	u.RawPath = ""
	if !strings.EqualFold(raw, u.EscapedPath()) {
		u.RawPath = raw
	}
}

// htmlBase returns the url in the base tag if it exists. Otherwise it returns an error.
func htmlBase(n *html.Node, currentURL *url.URL) (*url.URL, error) {
	base, err := htmlquery.Query(n, "//head/base[@href]")
	if err != nil || base == nil {
		return nil, errors.New("base path is missing or empty")
	}

	href := strings.TrimSpace(htmlquery.SelectAttr(base, "href"))
	parsed, err := url.Parse(href)
	if err != nil {
		return nil, errors.New("error parsing base path")
	}

	if parsed.Host == "" {
		parsed.Host = currentURL.Host
	}

	if parsed.Scheme == "" {
		parsed.Scheme = currentURL.Scheme
	}

	return parsed, nil
}
