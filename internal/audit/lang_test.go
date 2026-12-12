package audit

import "testing"

// Francis, 2026-12-12: the report is in French or English, as asked; when
// nothing is asked, it follows the default language of the audited site.
func TestReportLang(t *testing.T) {
	cases := []struct{ requested, site, fallback, want string }{
		{"en", "fr-FR", "fr", "en"},
		{"FR", "en-US", "fr", "fr"},
		{"", "fr-FR", "fr", "fr"},
		{"", "fr", "en", "fr"},
		{"", "en-GB", "fr", "en"},
		{"auto", "en-US", "fr", "en"},
		{"", "de-DE", "fr", "en"}, // no German report: English
		{"", "ja", "fr", "en"},
		{"", "", "fr", "fr"},  // no lang attribute: the configured language
		{"", " ", "en", "en"}, // same
		{"", "", "", "fr"},
		{"de", "fr-FR", "fr", "fr"}, // a language the report has not: the site's
	}
	for _, c := range cases {
		if got := ReportLang(c.requested, c.site, c.fallback); got != c.want {
			t.Errorf("ReportLang(%q, %q, %q) = %q, want %q", c.requested, c.site, c.fallback, got, c.want)
		}
	}
}

func TestRequestLang(t *testing.T) {
	for in, want := range map[string]string{"fr": "fr", " EN ": "en", "": "", "auto": "", "de": "", "en-US": ""} {
		if got := RequestLang(in); got != want {
			t.Errorf("RequestLang(%q) = %q, want %q", in, got, want)
		}
	}
}

// An English report is linked to the English report page; a report whose
// language is not settled yet goes to the page the request came from.
func TestReportURLFollowsTheLanguage(t *testing.T) {
	s := &Service{Cfg: Config{
		ReportURL:  "https://lafactory.com/fr/audit/{slug}/",
		ReportURLs: map[string]string{"en": "https://lafactory.com/audit/{slug}/"},
	}}
	a := &Audit{URL: "https://csm-research.com/"}
	if got := s.ReportURL(a); got != "https://lafactory.com/fr/audit/csm-research-com/" {
		t.Errorf("unsettled, no page language: %s", got)
	}
	if got := s.ReportURLIn(a, "en"); got != "https://lafactory.com/audit/csm-research-com/" {
		t.Errorf("unsettled, English page: %s", got)
	}
	a.Lang = "en"
	if got := s.ReportURLIn(a, "fr"); got != "https://lafactory.com/audit/csm-research-com/" {
		t.Errorf("English report asked from the French page: %s", got)
	}
	a.Lang = "fr"
	if got := s.ReportURL(a); got != "https://lafactory.com/fr/audit/csm-research-com/" {
		t.Errorf("French report: %s", got)
	}
	s.Cfg.ReportURLs = nil
	a.Lang = "en"
	if got := s.ReportURL(a); got != "https://lafactory.com/fr/audit/csm-research-com/" {
		t.Errorf("no English page configured: %s", got)
	}
}

// The AI writes in the report language, with that language's banned phrases.
func TestInterpreterWritesInTheReportLanguage(t *testing.T) {
	s := &Service{
		Interpreter: &Interpreter{Language: "French", Banned: []string{"fr only"}},
		Banned:      map[string][]string{"fr": {"fr only"}},
		Cfg:         Config{DefaultLang: "fr", LanguageName: "French"},
	}
	en := s.interpreter("en")
	if en.Language != "English" || len(en.Banned) != 0 {
		t.Errorf("English report: language %q, banned %v", en.Language, en.Banned)
	}
	fr := s.interpreter("fr")
	if fr.Language != "French" || len(fr.Banned) != 1 {
		t.Errorf("French report: language %q, banned %v", fr.Language, fr.Banned)
	}
	if s.Interpreter.Language != "French" {
		t.Error("the shared interpreter was changed")
	}
}
