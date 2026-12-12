package audit

import (
	"fmt"
	"testing"
)

// The linking section lists every weakly linked page, not eight examples.
func TestLinkingListsEveryWeakPage(t *testing.T) {
	home := &PageSignal{URL: "https://ex.com/", Status: 200}
	pages := []*PageSignal{home}
	for i := 0; i < 20; i++ {
		u := fmt.Sprintf("https://ex.com/p%d", i)
		home.Links = append(home.Links, u)
		pages = append(pages, &PageSignal{URL: u, Status: 200, Depth: 1})
	}
	l := BuildLinking(pages, "https://ex.com/", nil)
	if l == nil || len(l.Weak) != l.WeakCount || l.WeakCount != 20 {
		t.Fatalf("weak list: %+v", l)
	}
}

func TestLinkedFromNamesThePages(t *testing.T) {
	got := linkedFrom([]IssuePage{{URL: "https://ex.com/gone", From: []string{"https://ex.com/", "https://ex.com/a", "https://ex.com/b"}, FromMore: 2}}, 5, 2)
	want := "https://ex.com/gone, linked from https://ex.com/, https://ex.com/a and 3 more pages"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %q", got)
	}
}

// csm-research.com, 2026-12-12: 21 font files of fonts.gstatic.com made a
// "21 pages return an error" priority. Another server's files leave the
// address issues for one issue outside Google ranking.
func TestThirdPartyFilesAreNoPages(t *testing.T) {
	issues := []IssueSummary{{Type: "ERROR_40x", Priority: 1, Pages: 3, List: []IssuePage{
		{URL: "https://www.ex.com/gone", Status: 404},
		{URL: "https://fonts.gstatic.com/ea/a.woff2", Status: 404},
		{URL: "https://fonts.gstatic.com/ea/a.woff", Status: 404},
	}}}
	out := SplitThirdParty(issues, "ex.com")
	if len(out) != 2 || out[0].Type != "ERROR_40x" || out[0].Pages != 1 || len(out[0].List) != 1 || out[0].Examples[0] != "https://www.ex.com/gone" {
		t.Fatalf("site addresses: %+v", out)
	}
	if out[1].Type != ThirdPartyFile || out[1].Pages != 2 || len(out[1].List) != 2 {
		t.Fatalf("third party: %+v", out[1])
	}
	if s, h := SplitByGoogle(out); len(s) != 1 || len(h) != 1 {
		t.Fatalf("the third-party issue must sit outside Google ranking: %d %d", len(s), len(h))
	}
	only := SplitThirdParty([]IssueSummary{{Type: "ERROR_40x", Pages: 1, List: []IssuePage{{URL: "https://cdn.x.com/f.otf"}}}}, "www.ex.com")
	if len(only) != 1 || only[0].Type != ThirdPartyFile {
		t.Fatalf("an issue left with no address goes: %+v", only)
	}
}

func TestSheetMentions(t *testing.T) {
	css := "src: url(//fonts.gstatic.com/ea/notosansjapanese/v6/NotoSansJP-Thin.woff2) format('woff2');"
	if !sheetMentions(css, "https://fonts.googleapis.com/earlyaccess/notosansjapanese.css", "https://fonts.gstatic.com/ea/notosansjapanese/v6/NotoSansJP-Thin.woff2") {
		t.Error("protocol-relative url() not found")
	}
	if sheetMentions(css, "https://fonts.googleapis.com/x.css", "https://fonts.gstatic.com/ea/notosansjapanese/v6/NotoSansJP-Bold.woff2") {
		t.Error("another file matched")
	}
	if !sheetMentions("background:url(/img/bg.png)", "https://ex.com/a.css", "https://ex.com/img/bg.png") {
		t.Error("same-host path not found")
	}
}

// An orphan is a page of the site: not another server's file, not the bare
// domain redirecting to www. A redirect no page links to is no finding.
func TestPageIssuesKeepThePagesOfTheSite(t *testing.T) {
	issues := []IssueSummary{
		{Type: "ERROR_ORPHAN", Pages: 4, List: []IssuePage{
			{URL: "https://www.ex.com/lost", Status: 200},
			{URL: "https://ex.com/", Status: 301},
			{URL: "https://fonts.gstatic.com/a.woff2", Status: 404},
			{URL: "https://fonts.gstatic.com/b.woff2", Status: 404},
		}},
		{Type: "ERROR_30x", Pages: 2, List: []IssuePage{
			{URL: "https://ex.com/", Status: 301},
			{URL: "https://www.ex.com/old", Status: 301, From: []string{"https://www.ex.com/"}},
		}},
		{Type: "ERROR_LARGE_IMAGE", Pages: 1, List: []IssuePage{{URL: "https://i0.wp.com/www.ex.com/big.jpg", From: []string{"https://www.ex.com/"}}}},
	}
	out := SplitThirdParty(issues, "www.ex.com")
	got := map[string]IssueSummary{}
	for _, is := range out {
		got[is.Type] = is
	}
	if o := got["ERROR_ORPHAN"]; o.Pages != 1 || len(o.List) != 1 || o.List[0].URL != "https://www.ex.com/lost" {
		t.Errorf("orphans: %+v", o)
	}
	if r := got["ERROR_30x"]; r.Pages != 1 || r.List[0].URL != "https://www.ex.com/old" {
		t.Errorf("redirects: %+v", r)
	}
	if im := got["ERROR_LARGE_IMAGE"]; im.Pages != 1 {
		t.Errorf("an image of the site on its CDN stays: %+v", im)
	}
	if _, ok := got[ThirdPartyFile]; ok {
		t.Errorf("no failing address of another server here: %+v", got[ThirdPartyFile])
	}
}
