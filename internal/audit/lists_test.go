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
