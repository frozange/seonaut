package audit

import (
	"database/sql"
	"fmt"
	"strings"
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
	"ERROR_LOCALHOST_LINKS":        `SELECT url FROM links WHERE pagereport_id = ? AND (url LIKE '%://localhost%' OR url LIKE '%://127.%') UNION SELECT url FROM external_links WHERE pagereport_id = ? AND (url LIKE '%://localhost%' OR url LIKE '%://127.%') ORDER BY 1`,
}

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
		if targetIssues[issueType] {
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
