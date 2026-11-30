package page

import (
	"net/http"
	"strings"

	"github.com/stjudewashere/seonaut/internal/issues/errors"
	"github.com/stjudewashere/seonaut/internal/models"

	"golang.org/x/net/html"
)

// Returns a report_manager.PageIssueReporter with a callback function that checks
// if URL has undescore characters.
func NewUnderscoreURLReporter() *models.PageIssueReporter {
	c := func(pageReport *models.PageReport, htmlNode *html.Node, header *http.Header) bool {
		// Google's URL advice is about page URLs: font and upload file names
		// (87 on bigneurons.com, mostly fonts.gstatic.com) are not pages.
		if pageReport.MediaType != "" && pageReport.MediaType != "text/html" {
			return false
		}
		// A file served without Content-Type (leadeur.eu, 2026-11-30: the
		// .woff2 fonts of js_composer) is judged by its extension.
		if pageReport.MediaType == "" && assetFile(pageReport) {
			return false
		}
		// An error page is not a page of the site: the 404 font files of
		// leadeur.eu came back as text/html.
		if pageReport.StatusCode >= 400 {
			return false
		}
		// The advice is about the words of the path, not a query parameter name
		// (bigneurons.com: ?bn_lang=fr).
		if pageReport.ParsedURL != nil {
			return strings.Contains(pageReport.ParsedURL.Path, "_")
		}
		return strings.Contains(strings.SplitN(pageReport.URL, "?", 2)[0], "_")
	}

	return &models.PageIssueReporter{
		ErrorType: errors.ErrorUnderscoreURL,
		Callback:  c,
	}
}

var assetExt = map[string]bool{
	"woff": true, "woff2": true, "ttf": true, "otf": true, "eot": true, "svg": true,
	"css": true, "js": true, "map": true, "json": true, "xml": true, "txt": true,
	"jpg": true, "jpeg": true, "png": true, "gif": true, "webp": true, "avif": true, "ico": true,
	"pdf": true, "zip": true, "mp4": true, "webm": true, "mp3": true,
}

// assetFile reports a URL whose last path segment ends with a file extension
// that is never a web page.
func assetFile(pr *models.PageReport) bool {
	p := strings.SplitN(pr.URL, "?", 2)[0]
	p = strings.SplitN(p, "#", 2)[0]
	if pr.ParsedURL != nil {
		p = pr.ParsedURL.Path
	}
	seg := p[strings.LastIndex(p, "/")+1:]
	i := strings.LastIndex(seg, ".")
	if i < 0 {
		return false
	}
	return assetExt[strings.ToLower(seg[i+1:])]
}

// Returns a report_manager.PageIssueReporter with a callback function that checks
// if URL has a space characters.
func NewSpaceURLReporter() *models.PageIssueReporter {
	c := func(pageReport *models.PageReport, htmlNode *html.Node, header *http.Header) bool {
		return strings.Contains(pageReport.URL, " ")
	}

	return &models.PageIssueReporter{
		ErrorType: errors.ErrorSpaceURL,
		Callback:  c,
	}
}

// Returns a report_manager.PageIssueReporter with a callback function that checks
// if URL has multiple slash characters.
func NewMultipleSlashesReporter() *models.PageIssueReporter {
	c := func(pageReport *models.PageReport, htmlNode *html.Node, header *http.Header) bool {
		return strings.Contains(pageReport.ParsedURL.Path, "//")
	}

	return &models.PageIssueReporter{
		ErrorType: errors.ErrorMultipleSlashes,
		Callback:  c,
	}
}
