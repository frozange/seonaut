package audit

import "strings"

// reportLangs are the languages a report can be written in, with the name
// given to the AI.
var reportLangs = map[string]string{"fr": "French", "en": "English"}

// RequestLang reads the report language asked for: "fr" or "en", any case;
// anything else, "auto" or empty included, leaves the choice to the site and
// returns "".
func RequestLang(raw string) string {
	l := strings.ToLower(strings.TrimSpace(raw))
	if _, ok := reportLangs[l]; ok {
		return l
	}
	return ""
}

// LangName is the name of a report language given to the AI.
func LangName(lang string) string {
	if n, ok := reportLangs[lang]; ok {
		return n
	}
	return reportLangs["en"]
}

// ReportLang picks the language of a report. An explicit choice wins.
// Otherwise the report follows the default language of the audited site, the
// lang attribute of its home page: French for a French site, English for any
// other language, since a report is only written in French or English. A home
// page that declares no language keeps fallback.
func ReportLang(requested, siteLang, fallback string) string {
	if l := RequestLang(requested); l != "" {
		return l
	}
	switch primaryLang(strings.ToLower(strings.TrimSpace(siteLang))) {
	case "":
		if l := RequestLang(fallback); l != "" {
			return l
		}
		return "fr"
	case "fr":
		return "fr"
	default:
		return "en"
	}
}
