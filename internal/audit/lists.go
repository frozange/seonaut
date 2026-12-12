package audit

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Francis, 2026-12-12, on a priority that only said "21 pages return an
// error": an audit lists the pages, a vague summary does not, and the same
// holds for every other finding. Every issue of the report therefore carries
// the full list of the addresses it concerns. For an address that fails
// (error, redirect) the list also gives the pages of the site that link to it
// or load it, since that is where the fix is made; for a fault inside a page
// (broken external link, image without alt text) it gives the elements at
// fault.

// IssuePage is one address an issue concerns.
type IssuePage struct {
	URL    string `json:"url"`
	Status int    `json:"status,omitempty"`
	// From lists the pages of the site that link to the address or load it
	// (link, image, script, style sheet, frame), for an issue about the
	// address itself. FromMore counts the ones left out of From.
	From     []string `json:"from,omitempty"`
	FromMore int      `json:"from_more,omitempty"`
	// Items lists what is wrong inside the page, for an issue about its
	// content. ItemsMore counts the ones left out of Items.
	Items     []string `json:"items,omitempty"`
	ItemsMore int      `json:"items_more,omitempty"`
	// Sheets lists the style sheets that request the address (a font or an
	// image in a url()); From then lists the pages that load those sheets.
	Sheets []string `json:"sheets,omitempty"`
}

// FromCount is the number of pages linking to the address.
func (p IssuePage) FromCount() int { return len(p.From) + p.FromMore }

// ItemCount is the number of elements at fault in the page.
func (p IssuePage) ItemCount() int { return len(p.Items) + p.ItemsMore }

// Limits of what a report stores: an audit reads a few hundred pages, but one
// broken link in a footer sits on every one of them.
const (
	maxListed = 2000 // addresses per issue
	maxFrom   = 25   // linking pages per address
	maxItems  = 25   // elements per page
)

// targetIssues are about the address itself: the pages linking to it are
// listed with it.
var targetIssues = map[string]bool{
	"ERROR_30x": true, "ERROR_40x": true, "ERROR_50x": true, "ERROR_REDIRECT_CHAIN": true,
	"ERROR_REDIRECT_LOOP": true, "ERROR_TIMEOUT": true,
}

// itemQueries list, for an issue about the content of a page, the elements of
// that page at fault. Every ? is the page report id.
var itemQueries = map[string]string{
	"ERROR_EXTERNAL_LINK_BROKEN":   `SELECT CONCAT(url, ' (', status_code, ')') FROM external_links WHERE pagereport_id = ? AND (status_code >= 400 OR status_code = 0) ORDER BY 1`,
	"ERROR_EXTERNAL_LINK_REDIRECT": `SELECT CONCAT(url, ' (', status_code, ')') FROM external_links WHERE pagereport_id = ? AND status_code BETWEEN 300 AND 399 ORDER BY 1`,
	"ERROR_HTTP_LINKS":             `SELECT url FROM links WHERE pagereport_id = ? AND scheme = 'http' UNION SELECT url FROM external_links WHERE pagereport_id = ? AND url LIKE 'http:%' ORDER BY 1`,
	"ERROR_IMAGES_NO_ALT":          `SELECT url FROM images WHERE pagereport_id = ? AND (alt IS NULL OR alt = '') ORDER BY 1`,
	// The alt text itself, once: the image table holds every size of a srcset.
	"ERROR_LONG_ALT_TEXT":          `SELECT alt FROM images WHERE pagereport_id = ? AND CHAR_LENGTH(alt) > 100 GROUP BY alt ORDER BY 1`,
	"ERROR_LONG_TITLE":             pageField("title"),
	"ERROR_SHORT_TITLE":            pageField("title"),
	"ERROR_DUPLICATED_TITLE":       pageField("title"),
	"ERROR_LONG_DESCRIPTION":       pageField("description"),
	"ERROR_SHORT_DESCRIPTION":      pageField("description"),
	"ERROR_DUPLICATED_DESCRIPTION": pageField("description"),
	"ERROR_LOCALHOST_LINKS":        `SELECT url FROM links WHERE pagereport_id = ? AND (url LIKE '%://localhost%' OR url LIKE '%://127.%') UNION SELECT url FROM external_links WHERE pagereport_id = ? AND (url LIKE '%://localhost%' OR url LIKE '%://127.%') ORDER BY 1`,
}

// pageField lists a field of the page itself (its title, its description).
func pageField(col string) string {
	return `SELECT ` + col + ` FROM pagereports WHERE id = ?`
}

// usedIssues are about a file of the site (an image): the pages using it are
// listed with it, as for a failing address.
var usedIssues = map[string]bool{"ERROR_LARGE_IMAGE": true}

// FillIssueLists gives every issue the full list of what it concerns.
func (r *CrawlReader) FillIssueLists(crawlID int64, issues []IssueSummary) {
	for i := range issues {
		issues[i].List = r.IssueList(crawlID, issues[i].Type)
	}
}

// IssueList reads every address an issue of this type concerns, shallowest
// first, with the pages linking to it or the elements at fault.
func (r *CrawlReader) IssueList(crawlID int64, issueType string) []IssuePage {
	rows, err := r.DB.Query(`
		SELECT pagereports.id, pagereports.url, MAX(pagereports.status_code), MIN(pagereports.depth) AS d
		FROM issues
		INNER JOIN issue_types ON issue_types.id = issues.issue_type_id
		INNER JOIN pagereports ON pagereports.id = issues.pagereport_id
		WHERE issues.crawl_id = ? AND issue_types.type = ?
		GROUP BY pagereports.id, pagereports.url
		ORDER BY d ASC, pagereports.url ASC
		LIMIT ?`, crawlID, issueType, maxListed)
	if err != nil {
		return nil
	}
	var ids []int64
	var out []IssuePage
	for rows.Next() {
		var id int64
		var p IssuePage
		var status, depth sql.NullInt64
		if rows.Scan(&id, &p.URL, &status, &depth) == nil {
			p.Status = int(status.Int64)
			ids = append(ids, id)
			out = append(out, p)
		}
	}
	rows.Close()

	q, hasItems := itemQueries[issueType]
	for i := range out {
		if targetIssues[issueType] || usedIssues[issueType] {
			out[i].From, out[i].FromMore = r.linkingPages(crawlID, ids[i], out[i].URL)
		}
		if hasItems {
			out[i].Items, out[i].ItemsMore = r.pageItems(q, ids[i])
		}
	}
	return out
}

// linkingPages returns the crawled pages that link to the address or load it,
// shallowest first.
func (r *CrawlReader) linkingPages(crawlID, reportID int64, target string) ([]string, int) {
	rows, err := r.DB.Query(`
		SELECT src.url FROM (
			SELECT l.pagereport_id AS id FROM links l
				INNER JOIN pagereports t ON t.id = ? AND l.crawl_id = t.crawl_id AND l.url_hash = t.url_hash
			UNION SELECT pagereport_id FROM images WHERE crawl_id = ? AND url = ?
			UNION SELECT pagereport_id FROM scripts WHERE crawl_id = ? AND url = ?
			UNION SELECT pagereport_id FROM styles WHERE crawl_id = ? AND url = ?
			UNION SELECT pagereport_id FROM iframes WHERE crawl_id = ? AND url = ?
		) refs
		INNER JOIN pagereports src ON src.id = refs.id AND src.crawled = 1
		WHERE src.id <> ?
		ORDER BY src.depth ASC, src.url ASC`,
		reportID, crawlID, target, crawlID, target, crawlID, target, crawlID, target, reportID)
	if err != nil {
		return nil, 0
	}
	defer rows.Close()
	return firstColumn(rows, maxFrom)
}

// pageItems runs an item query for one page report.
func (r *CrawlReader) pageItems(query string, reportID int64) ([]string, int) {
	var args []interface{}
	for _, c := range query {
		if c == '?' {
			args = append(args, reportID)
		}
	}
	rows, err := r.DB.Query(query, args...)
	if err != nil {
		return nil, 0
	}
	defer rows.Close()
	return firstColumn(rows, maxItems)
}

// firstColumn reads distinct non-empty values of a one-column result: up to
// max of them, and the count of the others.
func firstColumn(rows *sql.Rows, max int) ([]string, int) {
	var out []string
	more := 0
	seen := map[string]bool{}
	for rows.Next() {
		var v sql.NullString
		if rows.Scan(&v) != nil || !v.Valid || v.String == "" || seen[v.String] {
			continue
		}
		seen[v.String] = true
		if len(out) < max {
			out = append(out, v.String)
		} else {
			more++
		}
	}
	return out, more
}

// linkedFrom tells the AI, for a few failing addresses, which pages link to
// them, so that its advice can name where to fix: "url, linked from a, b".
func linkedFrom(list []IssuePage, addresses, pages int) []string {
	var out []string
	for _, p := range list {
		if len(p.From) == 0 {
			continue
		}
		from := p.From
		if len(from) > pages {
			from = from[:pages]
		}
		line := p.URL + ", linked from " + strings.Join(from, ", ")
		if more := p.FromCount() - len(from); more > 0 {
			line += fmt.Sprintf(" and %d more pages", more)
		}
		out = append(out, line)
		if len(out) == addresses {
			break
		}
	}
	return out
}

// ThirdPartyFile is the issue that gathers the failing addresses of another
// server (fonts, scripts, style sheets the pages request). csm-research.com,
// 2026-12-12: "21 pages return an error" were 21 Japanese font files on
// fonts.gstatic.com, requested by a Google Fonts sheet. They are no page of
// the site, nobody clicks them, and Google does not rank pages on them.
const ThirdPartyFile = "AUDIT_THIRD_PARTY_FILE"

// sameSite tells whether an address is on the audited host, www or not.
func sameSite(raw, host string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	trim := func(h string) string { return strings.TrimPrefix(strings.ToLower(h), "www.") }
	return trim(u.Hostname()) == trim(strings.Split(host, ":")[0])
}

// SplitThirdParty keeps in each issue the addresses it is about. The failing
// addresses of other servers leave the address issues (errors, redirects) for
// one ThirdPartyFile issue; other servers' files leave the page issues (an
// orphan, a slow answer, a missing header are about the site's own pages); a
// redirect no page links to (the address the audit started from) and an
// orphan that answers no page (a redirect, an error) are dropped. Reviewed on
// csm-research.com, 2026-12-12: "22 orphan pages" were 21 Google font files
// and the bare domain redirecting to www.
func SplitThirdParty(issues []IssueSummary, host string) []IssueSummary {
	var out []IssueSummary
	third := IssueSummary{Type: ThirdPartyFile, Priority: 3}
	for _, is := range issues {
		if len(is.List) == 0 {
			out = append(out, is)
			continue
		}
		var kept, moved []IssuePage
		dropped := 0
		for _, p := range is.List {
			own := sameSite(p.URL, host)
			switch {
			case targetIssues[is.Type] && !own:
				moved = append(moved, p)
			case !own && !usedIssues[is.Type]:
				dropped++
			case is.Type == "ERROR_30x" && len(p.From) == 0 && len(p.Sheets) == 0:
				dropped++
			case is.Type == "ERROR_ORPHAN" && p.Status != 0 && p.Status != 200:
				dropped++
			default:
				kept = append(kept, p)
			}
		}
		if len(moved) == 0 && dropped == 0 {
			out = append(out, is)
			continue
		}
		third.List = append(third.List, moved...)
		third.Pages += len(moved)
		is.Pages -= len(moved) + dropped
		if is.Pages <= 0 || len(kept) == 0 {
			continue
		}
		is.List = kept
		is.Examples = nil
		for _, p := range kept {
			if len(is.Examples) == 5 {
				break
			}
			is.Examples = append(is.Examples, p.URL)
		}
		out = append(out, is)
	}
	if third.Pages > 0 {
		for _, p := range third.List {
			if len(third.Examples) == 5 {
				break
			}
			third.Examples = append(third.Examples, p.URL)
		}
		out = append(out, third)
	}
	return out
}

// cssFiles lists the style sheets the crawl fetched.
func (r *CrawlReader) cssFiles(crawlID int64) []string {
	rows, err := r.DB.Query(`SELECT url FROM pagereports WHERE crawl_id = ? AND content_type LIKE 'text/css%' AND status_code = 200 ORDER BY depth, url LIMIT 200`, crawlID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	list, _ := firstColumn(rows, 200)
	return list
}

// pagesLoading lists the crawled pages that load a style sheet.
func (r *CrawlReader) pagesLoading(crawlID int64, sheet string) ([]string, int) {
	rows, err := r.DB.Query(`
		SELECT src.url FROM styles s
		INNER JOIN pagereports src ON src.id = s.pagereport_id AND src.crawled = 1
		WHERE s.crawl_id = ? AND s.url = ?
		ORDER BY src.depth ASC, src.url ASC`, crawlID, sheet)
	if err != nil {
		return nil, 0
	}
	defer rows.Close()
	return firstColumn(rows, maxFrom)
}

// sheetMentions tells whether a style sheet requests an address: in full,
// without its scheme, or by its path when both are on the same host.
func sheetMentions(body, sheet, target string) bool {
	if strings.Contains(body, target) {
		return true
	}
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	if strings.Contains(body, "//"+u.Host+u.EscapedPath()) {
		return true
	}
	s, err := url.Parse(sheet)
	return err == nil && s.Host == u.Host && u.EscapedPath() != "/" && strings.Contains(body, u.EscapedPath())
}

// FillSheetSources finds, for the failing addresses no page links to or loads,
// the style sheets that request them, and the pages that load those sheets.
// A sheet loaded through another one's @import is traced one level up.
func (r *CrawlReader) FillSheetSources(ctx context.Context, client *http.Client, ua string, crawlID int64, issues []IssueSummary) {
	var sheets []string
	bodies := map[string]string{}
	body := func(sheet string) string {
		if b, ok := bodies[sheet]; ok {
			return b
		}
		bodies[sheet] = fetchSheet(ctx, client, ua, sheet)
		return bodies[sheet]
	}
	loaded := false
	for i := range issues {
		if !targetIssues[issues[i].Type] {
			continue
		}
		for j := range issues[i].List {
			p := &issues[i].List[j]
			if len(p.From) > 0 {
				continue
			}
			if !loaded {
				sheets, loaded = r.cssFiles(crawlID), true
			}
			for _, sh := range sheets {
				if sh != p.URL && sheetMentions(body(sh), sh, p.URL) {
					p.Sheets = append(p.Sheets, sh)
				}
			}
			seen := map[string]bool{}
			for _, sh := range p.Sheets {
				pages, _ := r.pagesLoading(crawlID, sh)
				if len(pages) == 0 {
					for _, parent := range sheets {
						if parent != sh && sheetMentions(body(parent), parent, sh) {
							more, _ := r.pagesLoading(crawlID, parent)
							pages = append(pages, more...)
						}
					}
				}
				for _, pg := range pages {
					if seen[pg] {
						continue
					}
					seen[pg] = true
					if len(p.From) < maxFrom {
						p.From = append(p.From, pg)
					} else {
						p.FromMore++
					}
				}
			}
		}
	}
}

// fetchSheet reads a style sheet, 2 MB at most.
func fetchSheet(ctx context.Context, client *http.Client, ua, sheet string) string {
	if client == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sheet, nil)
	if err != nil {
		return ""
	}
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return string(b)
}
