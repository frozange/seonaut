package routes

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stjudewashere/seonaut/internal/audit"
	"github.com/stjudewashere/seonaut/internal/services"
)

// Francis, 2026-12-12: "21 pages return an error" is a summary, not an audit.
// Every finding lists its pages, and a broken address lists the pages that
// link to it.
func TestFindingsListEveryPage(t *testing.T) {
	res := lotAResult()
	res.Issues = []audit.IssueSummary{{Type: "ERROR_40x", Priority: 1, Pages: 2, Examples: []string{"https://ex.com/gone"},
		List: []audit.IssuePage{
			{URL: "https://ex.com/gone", Status: 404, From: []string{"https://ex.com/", "https://ex.com/blog/"}, FromMore: 3},
			{URL: "https://ex.com/caf%C3%A9", Status: 410, From: []string{"https://ex.com/menu/"}},
		}}}
	res.Hygiene = append(res.Hygiene, audit.IssueSummary{Type: audit.ThirdPartyFile, Priority: 3, Pages: 2, List: []audit.IssuePage{
		{URL: "https://fonts.gstatic.com/ea/a.woff2", Status: 404, Sheets: []string{"https://fonts.googleapis.com/earlyaccess/a.css"}, From: []string{"https://ex.com/jp/"}},
		{URL: "https://fonts.gstatic.com/ea/b.woff2", Status: 404, Sheets: []string{"https://fonts.googleapis.com/earlyaccess/a.css"}, From: []string{"https://ex.com/jp/"}},
	}})
	res.Structured.Families[0].ErrorList = []string{"https://ex.com/p1", "https://ex.com/p2"}
	res.Linking.Weak = append(res.Linking.Weak, audit.LinkedPage{URL: "https://ex.com/orphan"})
	res.Linking.Orphans = 2
	res.Priorities = append(res.Priorities,
		audit.Priority{ID: "t:ERROR_40x", Source: "technical", Level: 1, Title: "ERROR_40x", Pages: 2},
		audit.Priority{ID: "m:linking", Source: "technical", Level: 3, Title: "AUDIT_PRIO_LINKING", Pages: 2},
	)
	lists := priorityLists(res)
	if got := len(lists["t:ERROR_40x"]); got != 2 {
		t.Fatalf("40x list: %d rows, want 2", got)
	}
	if got := len(lists["m:linking"]); got != 2 {
		t.Errorf("orphan list: %d rows, want 2 (/p9 and /orphan)", got)
	}
	a := &audit.Audit{URL: "https://ex.com/", Result: res}
	if rows := issueListRows(res.Hygiene[len(res.Hygiene)-1]); len(rows) != 1 || len(rows[0].Also) != 1 {
		t.Errorf("two fonts of one sheet loaded by the same pages make one block: %+v", rows)
	}
	out := renderFR(t, "audit_fragment", &fragmentView{Report: newReportView(a, "fr", true)})
	if i := strings.Index(out, "AUDIT_"); i >= 0 {
		t.Fatalf("untranslated key: %s", out[i:i+60])
	}
	for _, s := range []string{"https://ex.com/gone", "404", "https://ex.com/café", "410", "Lien présent sur :", "/blog/", "/menu/", "et 3 autres", "https://ex.com/orphan",
		"Fichiers d&#39;un autre serveur en erreur", "2 fichiers concernés", "https://fonts.gstatic.com/ea/b.woff2", "Demandé par la feuille de style :", "https://fonts.googleapis.com/earlyaccess/a.css", "Feuille de style chargée par :", "/jp/"} {
		if !strings.Contains(out, s) {
			t.Errorf("report misses %q", s)
		}
	}
}

// A report saved before the lists still shows its examples.
func TestOldReportsShowTheirExamples(t *testing.T) {
	rows := issueListRows(audit.IssueSummary{Type: "ERROR_40x", Examples: []string{"https://ex.com/a%20b"}})
	if len(rows) != 1 || rows[0].URL != "https://ex.com/a b" {
		t.Fatalf("rows = %+v", rows)
	}
}

// csm-research.com, 2026-12-12: the English report read "Match : Partial",
// "Breadcrumb step : ..." and « quoted » searches, French typography written
// in the template. Quotes and colons now come from the language.
func TestEnglishReportHasEnglishTypography(t *testing.T) {
	tr, err := services.NewTranslator("../../translations", "en")
	if err != nil {
		t.Fatal(err)
	}
	r, err := services.NewRenderer(&services.RendererConfig{TemplatesFolder: "../../web/templates"}, tr)
	if err != nil {
		t.Fatal(err)
	}
	a := &audit.Audit{URL: "https://ex.com/", Lang: "en", Result: lotAResult()}
	var b bytes.Buffer
	r.RenderTemplate(&b, "audit_fragment", &PageView{Lang: "en", Theme: "dark", PageTitle: "T", Data: &fragmentView{Report: newReportView(a, "en", true)}}, "en")
	out := b.String()
	if i := strings.Index(out, "<style"); i >= 0 {
		if j := strings.Index(out[i:], "</style>"); j >= 0 {
			out = out[:i] + out[i+j:]
		}
	}
	for _, bad := range []string{"«", "»", " : ", "AUDIT_"} {
		if i := strings.Index(out, bad); i >= 0 {
			t.Errorf("English report holds %q: %s", bad, out[max(0, i-60):min(len(out), i+60)])
		}
	}
	if !strings.Contains(out, "“pompe piscine”") {
		t.Error("searches are not quoted the English way")
	}
}

// A home page is named on its search card: "Page /" and "Page /en" mean
// nothing to the owner of the site.
func TestQueryCardsNameHomePages(t *testing.T) {
	res := lotAResult()
	res.AI.TargetQueries = []audit.TargetQuery{
		{Page: "https://ex.com/", Query: "q1", Alignment: "good"},
		{Page: "https://ex.com/en", Query: "q2", Alignment: "good"},
		{Page: "https://ex.com/journal", Query: "q3", Alignment: "good"},
	}
	a := &audit.Audit{URL: "https://ex.com/", Lang: "fr", Result: res}
	out := renderFR(t, "audit_fragment", &fragmentView{Report: newReportView(a, "fr", true)})
	for _, want := range []string{
		`<p class="path">Page d&#39;accueil</p>`,
		`<p class="path">Page d&#39;accueil (/en)</p>`,
		`<p class="path">Page /journal</p>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
}
