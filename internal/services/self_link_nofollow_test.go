package services_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stjudewashere/seonaut/internal/services"
)

// WordPress prints a hidden "cancel reply" link to the page's own #respond
// with rel="nofollow". On csm-research.com (2026-12-12) it made every article
// "an indexable page linked with nofollow". A self link hides nothing: it must
// not count as a nofollow link, while a nofollow link to another page still does.
func TestSelfLinkNofollowIsNotReported(t *testing.T) {
	u, _ := url.Parse("https://example.com/ja/%e4%ba%8c/")
	body := []byte(`<html><head></head><body>
		<a rel="nofollow" id="cancel-comment-reply-link" href="/ja/%E4%BA%8C/#respond" style="display:none;">Cancel</a>
		<a rel="nofollow" href="https://example.com/other-page/">Other</a>
	</body></html>`)
	headers := http.Header{"Content-Type": []string{"text/html"}}

	pr, _, err := services.NewHTMLParser(u, 200, &headers, body, int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	if len(pr.Links) != 2 {
		t.Fatalf("want 2 links, got %d", len(pr.Links))
	}
	if pr.Links[0].NoFollow {
		t.Errorf("self link %q reported as nofollow", pr.Links[0].URL)
	}
	if !pr.Links[1].NoFollow {
		t.Errorf("nofollow link to another page %q not reported", pr.Links[1].URL)
	}
}
