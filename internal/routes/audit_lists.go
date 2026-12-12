package routes

import (
	"net/url"
	"strings"

	"github.com/stjudewashere/seonaut/internal/audit"
)

// listRow is one address of a finding, as the report lists it: the address,
// its status, the pages of the site that link to it, the elements at fault.
type listRow struct {
	URL       string
	Status    int
	From      []string
	FromMore  int
	Items     []string
	ItemsMore int
	Sheets    []string // style sheets requesting the address
	FromKey   string   // translation key of the label above From
	Also      []string // other addresses with the same sources, merged
}

// sameSources tells whether two rows come from the same sheets and pages.
func sameSources(a, b listRow) bool {
	if a.Status != b.Status || a.FromMore != b.FromMore || len(a.From)+len(a.Sheets) == 0 ||
		strings.Join(a.From, "\n") != strings.Join(b.From, "\n") || strings.Join(a.Sheets, "\n") != strings.Join(b.Sheets, "\n") {
		return false
	}
	return len(a.Items) == 0 && len(b.Items) == 0
}

// readable decodes an address for reading: "5000m²", not "5000m%c2%b2".
func readable(raw string) string {
	if dec, err := url.PathUnescape(raw); err == nil {
		return dec
	}
	return raw
}

// issueListRows turns the stored list of an issue into rows. Reports saved
// before the lists existed only have their examples.
func issueListRows(is audit.IssueSummary) []listRow {
	var out []listRow
	if len(is.List) == 0 {
		for _, e := range is.Examples {
			out = append(out, listRow{URL: readable(e)})
		}
		return out
	}
	for _, p := range is.List {
		r := listRow{URL: readable(p.URL), FromMore: p.FromMore, ItemsMore: p.ItemsMore}
		if p.Status >= 300 {
			r.Status = p.Status // an error or a redirect, worth reading
		}
		for _, f := range p.From {
			r.From = append(r.From, pagePath(f))
		}
		for _, sh := range p.Sheets {
			r.Sheets = append(r.Sheets, readable(sh))
		}
		for _, it := range p.Items {
			r.Items = append(r.Items, readable(it))
		}
		switch {
		case len(r.Sheets) > 0:
			r.FromKey = "AUDIT_LIST_LOADED"
		case is.Type == "ERROR_LARGE_IMAGE":
			r.FromKey = "AUDIT_LIST_USED"
		default:
			r.FromKey = "AUDIT_LIST_FROM"
		}
		// 21 fonts of one sheet loaded by the same 21 pages: one block, not 21.
		if n := len(out); n > 0 && sameSources(out[n-1], r) {
			out[n-1].Also = append(out[n-1].Also, r.URL)
			continue
		}
		out = append(out, r)
	}
	return out
}

// urlRows lists plain addresses.
func urlRows(list []string) []listRow {
	var out []listRow
	for _, u := range list {
		out = append(out, listRow{URL: readable(u)})
	}
	return out
}

// priorityLists gives every priority about pages the full list of the pages
// it concerns, keyed by priority ID.
func priorityLists(res *audit.Result) map[string][]listRow {
	out := map[string][]listRow{}
	for _, is := range append(append([]audit.IssueSummary{}, res.Issues...), res.Hygiene...) {
		if rows := issueListRows(is); len(rows) > 0 {
			out["t:"+is.Type] = rows
		}
	}
	if f := res.Structured.Family("product"); f != nil {
		list := f.ErrorList
		if len(list) == 0 {
			// Reports saved before the full list: the pages of the errors.
			seen := map[string]bool{}
			for _, p := range f.Problems {
				for _, u := range p.Examples {
					if p.Severity == "error" && !seen[u] {
						seen[u] = true
						list = append(list, u)
					}
				}
			}
		}
		if rows := urlRows(list); len(rows) > 0 {
			out["m:structured"] = rows
		}
	}
	var dups []listRow
	for _, g := range res.Duplicates {
		var pages []string
		for _, u := range g.Pages {
			pages = append(pages, readable(u))
		}
		dups = append(dups, listRow{URL: strings.Join(pages, " · ")})
	}
	if len(dups) > 0 {
		out["m:duplicates"] = dups
	}
	if l := res.Linking; l != nil {
		var orphans []string
		for _, p := range l.Weak {
			if p.Inlinks == 0 {
				orphans = append(orphans, p.URL)
			}
		}
		if rows := urlRows(orphans); len(rows) > 0 {
			out["m:linking"] = rows
		}
	}
	return out
}
