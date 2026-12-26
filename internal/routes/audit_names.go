package routes

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stjudewashere/seonaut/internal/audit"
)

// nameWord matches a word, hyphenated names included ("Île-de-France").
var nameWord = regexp.MustCompile(`\p{L}+(?:-\p{L}+)*`)

// midSentence matches the text before a word that does not open a sentence.
var midSentence = regexp.MustCompile(`(?:[\p{L}\p{N}],? |[\p{L}\p{N}]['’])$`)

// properNames maps the lowercase form of a proper noun to the way the report
// writes it ("aÿ": "Aÿ"). A word qualifies when the report always gives it a
// capital, in the middle of a sentence too, and when it belongs to the brand
// or to the area of the business. Inner capitals ("ecoFINISH") need no more.
// A word the site itself writes in lowercase is a common noun: "champagne",
// the wine, is not the region.
func properNames(res *audit.Result) map[string]string {
	ai := res.AI
	known := map[string]bool{}
	for _, t := range append([]string{ai.Business.Area}, ai.Business.BrandTerms...) {
		for _, w := range nameWord.FindAllString(t, -1) {
			if l := strings.ToLower(w); l != w {
				known[l] = true
			}
		}
	}
	prose := []string{ai.Business.Offer, ai.Business.Audience, ai.Business.Area, ai.Summary, ai.Conclusion}
	for _, c := range ai.Criteria {
		prose = append(prose, c.Verdict, c.Why, c.Detail)
	}
	for _, s := range ai.Strengths {
		prose = append(prose, s.Text)
	}
	for _, q := range append(append([]audit.TargetQuery{}, ai.TargetQueries...), ai.DroppedQueries...) {
		prose = append(prose, q.Comment)
	}
	lower := map[string]bool{}
	for _, p := range res.Priorities {
		addLowercase(lower, p.Title, p.Impact, p.Action)
	}
	for _, p := range res.KeyPages {
		addLowercase(lower, p.Title, p.Description, p.H1)
		addLowercase(lower, p.Headings...)
	}
	addLowercase(lower, prose...)
	count := map[string]int{}
	for _, t := range prose {
		for _, m := range nameWord.FindAllStringIndex(t, -1) {
			w := t[m[0]:m[1]]
			if w != strings.ToLower(w) && midSentence.MatchString(t[:m[0]]) {
				count[w]++
			}
		}
	}
	names := map[string]string{}
	for w, n := range count {
		l := strings.ToLower(w)
		if lower[l] || (!known[l] && !innerCapital(w)) {
			continue
		}
		if best, ok := names[l]; !ok || n > count[best] || (n == count[best] && w < best) {
			names[l] = w
		}
	}
	return names
}

// addLowercase records the words written without any capital in the texts.
func addLowercase(lower map[string]bool, texts ...string) {
	for _, t := range texts {
		for _, w := range nameWord.FindAllString(t, -1) {
			if w == strings.ToLower(w) {
				lower[w] = true
			}
		}
	}
}

// innerCapital reports a capital after the first letter, as in "ecoFINISH".
func innerCapital(w string) bool {
	_, size := utf8.DecodeRuneInString(w)
	return strings.IndexFunc(w[size:], unicode.IsUpper) >= 0
}

// withNames writes the proper nouns of a search with their capitals. Words
// that already carry one are left alone.
func withNames(query string, names map[string]string) string {
	return nameWord.ReplaceAllStringFunc(query, func(w string) string {
		if n, ok := names[w]; ok {
			return n
		}
		return w
	})
}
