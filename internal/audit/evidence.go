package audit

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/net/html"
)

// CrawlReader reads what the SEOnaut crawler stored for one crawl.
type CrawlReader struct {
	DB *sql.DB
}

// Facts returns the crawl level measurements.
func (r *CrawlReader) Facts(crawlID int64) (SiteFacts, error) {
	var f SiteFacts
	var start, end sql.NullTime
	err := r.DB.QueryRow(`
		SELECT total_urls, blocked_by_robotstxt, noindex, robotstxt_exists, sitemap_exists,
			sitemap_blocked, critical_issues, alert_issues, warning_issues, start, end
		FROM crawls WHERE id = ?`, crawlID).Scan(&f.PagesCrawled, &f.BlockedByRobots, &f.Noindex,
		&f.RobotstxtExists, &f.SitemapExists, &f.SitemapIsBlocked, &f.CriticalIssues,
		&f.AlertIssues, &f.WarningIssues, &start, &end)
	if err != nil {
		return f, err
	}
	if start.Valid && end.Valid {
		f.DurationSeconds = int(end.Time.Sub(start.Time).Seconds())
	}
	// total_urls counts images, scripts and styles too: the report speaks of
	// pages, so it reads the HTML pages (sel-tech.fr, 2026-11-27: 46 pages
	// shown as "500 pages, limit reached").
	f.URLsCrawled = f.PagesCrawled
	var pages int
	if err := r.DB.QueryRow(`SELECT COUNT(*) FROM pagereports
		WHERE crawl_id = ? AND media_type = "text/html"`, crawlID).Scan(&pages); err == nil {
		f.PagesCrawled = pages
	}
	return f, nil
}

// Issues returns every issue type found, with the number of pages affected and
// up to examples URLs each, most widespread first within each priority.
func (r *CrawlReader) Issues(crawlID int64, examples int) ([]IssueSummary, int, error) {
	rows, err := r.DB.Query(`
		SELECT issue_types.type, issue_types.priority, COUNT(DISTINCT issues.pagereport_id) AS c
		FROM issues
		INNER JOIN issue_types ON issue_types.id = issues.issue_type_id
		WHERE issues.crawl_id = ?
		GROUP BY issue_types.id, issue_types.type, issue_types.priority
		ORDER BY issue_types.priority ASC, c DESC`, crawlID)
	if err != nil {
		return nil, 0, err
	}
	var out []IssueSummary
	for rows.Next() {
		var s IssueSummary
		if err := rows.Scan(&s.Type, &s.Priority, &s.Pages); err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, s)
	}
	rows.Close()

	for i := range out {
		ex, err := r.DB.Query(`
			SELECT DISTINCT pagereports.url
			FROM issues
			INNER JOIN issue_types ON issue_types.id = issues.issue_type_id
			INNER JOIN pagereports ON pagereports.id = issues.pagereport_id
			WHERE issues.crawl_id = ? AND issue_types.type = ?
			ORDER BY pagereports.depth ASC, pagereports.url ASC
			LIMIT ?`, crawlID, out[i].Type, examples)
		if err != nil {
			return nil, 0, err
		}
		for ex.Next() {
			var u string
			if ex.Scan(&u) == nil {
				out[i].Examples = append(out[i].Examples, u)
			}
		}
		ex.Close()
		if out[i].Type == "ERROR_CANONICAL_OTHER_LANGUAGE" {
			out[i].Context, out[i].Langs = r.canonicalContext(crawlID, examples)
		}
	}

	var total int
	if err := r.DB.QueryRow(`SELECT COUNT(*) FROM issue_types`).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total - len(out), nil
}

// blogPath matches URLs that belong to a blog, an archive or a listing: they are
// sampled, never treated as the main pages of the site.
var blogPath = regexp.MustCompile(`(?i)/(blog|news|actualites?|articles?|category|categorie|tag|author|auteur|page|feed|20\d\d)(/|$)`)

// KeyPages returns the main pages of the site: the home page first, then the
// shallowest, most linked HTML pages that are not blog posts or listings.
func (r *CrawlReader) KeyPages(crawlID int64, home string, max int) ([]PageFacts, error) {
	rows, err := r.DB.Query(`
		SELECT p.url, p.depth, p.title, p.description, p.h1, p.words, p.lang,
			(SELECT COUNT(*) FROM links l WHERE l.crawl_id = p.crawl_id AND l.url_hash = p.url_hash) AS inlinks
		FROM pagereports p
		WHERE p.crawl_id = ? AND p.crawled = 1 AND p.status_code = 200
			AND p.media_type = 'text/html' AND p.noindex = 0 AND p.depth <= 3
		ORDER BY p.depth ASC, inlinks DESC
		LIMIT 400`, crawlID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var all []PageFacts
	for rows.Next() {
		var p PageFacts
		if err := rows.Scan(&p.URL, &p.Depth, &p.Title, &p.Description, &p.H1, &p.Words, &p.Lang, &p.Inlinks); err != nil {
			return nil, err
		}
		all = append(all, p)
	}
	return pickKeyPages(all, home, max), rows.Err()
}

func pickKeyPages(all []PageFacts, home string, max int) []PageFacts {
	homeNorm := strings.TrimRight(home, "/")
	var out, rest []PageFacts
	for _, p := range all {
		if strings.TrimRight(p.URL, "/") == homeNorm {
			out = append([]PageFacts{p}, out...)
			continue
		}
		u, err := url.Parse(p.URL)
		if err != nil || blogPath.MatchString(u.Path) || u.RawQuery != "" {
			continue
		}
		rest = append(rest, p)
	}
	sort.SliceStable(rest, func(i, j int) bool {
		if rest[i].Depth != rest[j].Depth {
			return rest[i].Depth < rest[j].Depth
		}
		return rest[i].Inlinks > rest[j].Inlinks
	})
	for _, p := range rest {
		if len(out) >= max {
			break
		}
		out = append(out, p)
	}
	return out
}

// PageContent is what a fresh fetch of a page gives the AI.
type PageContent struct {
	Text     string   // visible main text, without navigation, header, footer and forms
	Headings []string // h1 to h4, in order
	Footer   string   // footer text: legal notice, address and phone usually live there
	Actions  []string // buttons and button-like links, header included
	Contacts []string // tel: and mailto: links
	// Forms the page shows, one line each: visible fields and button. The text
	// extraction skips forms, so without this a contact page reads as empty.
	Forms []string
	// Other language versions the page declares (hreflang), "lang: url".
	Alternates []string
}

// PageText fetches a page through the guarded client and returns its content.
func PageText(ctx context.Context, client *http.Client, userAgent, pageURL string, maxWords int) (*PageContent, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	doc, err := html.Parse(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	pc := &PageContent{}
	pc.Text, pc.Headings = extractTextWithAlts(doc)
	pc.Text = firstWords(pc.Text, maxWords)
	pc.Footer, pc.Actions, pc.Contacts = extractChrome(doc)
	pc.Forms = extractForms(doc)
	pc.Alternates = extractAlternates(doc)
	return pc, nil
}

func firstWords(s string, n int) string {
	words := strings.Fields(s)
	if len(words) > n {
		words = words[:n]
	}
	return strings.Join(words, " ")
}

var buttonClass = regexp.MustCompile(`(?i)(^|[\s_-])(btn|button|cta)([\s_-]|$)`)

// extractChrome reads what extractText leaves out on purpose: the footer, the
// calls to action (often in the header or the hero) and the contact links.
func extractChrome(doc *html.Node) (footer string, actions, contacts []string) {
	var footers []string
	seen := map[string]bool{}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "svg", "template":
				return
			case "footer":
				footers = append(footers, strings.Join(strings.Fields(nodeText(n)), " "))
			case "a", "button":
				text := collapseRepeat(strings.Join(strings.Fields(nodeText(n)), " "))
				href := attr(n, "href")
				lower := strings.ToLower(href)
				if (strings.HasPrefix(lower, "tel:") || strings.HasPrefix(lower, "mailto:")) && !seen[lower] && len(contacts) < 8 {
					seen[lower] = true
					contacts = append(contacts, href)
				}
				isButton := n.Data == "button" || attr(n, "role") == "button" || buttonClass.MatchString(attr(n, "class"))
				key := text + "|" + href
				if isButton && text != "" && len(text) < 80 && !seen[key] && len(actions) < 15 {
					seen[key] = true
					if href != "" {
						text += " -> " + href
					}
					actions = append(actions, text)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return firstWords(strings.Join(footers, " "), 250), actions, contacts
}

// collapseRepeat folds a label made of the same words twice ("Brief Brief")
// into one copy. Responsive themes put a desktop and a mobile label in the same
// button and hide one with CSS, which the extraction cannot see: the visitor
// reads the label once.
func collapseRepeat(text string) string {
	words := strings.Fields(text)
	half := len(words) / 2
	if half == 0 || len(words)%2 != 0 {
		return text
	}
	if strings.Join(words[:half], " ") != strings.Join(words[half:], " ") {
		return text
	}
	return strings.Join(words[:half], " ")
}

// extractForms describes each form by its visible fields and its button.
func extractForms(doc *html.Node) []string {
	labels := map[string]string{}
	var collect func(n *html.Node)
	collect = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "label" && attr(n, "for") != "" {
			labels[attr(n, "for")] = strings.Join(strings.Fields(nodeText(n)), " ")
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	collect(doc)

	var out []string
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "form" && !unseen(n) && len(out) < 5 {
			var fields []string
			button := ""
			var inner func(c *html.Node)
			inner = func(c *html.Node) {
				if c.Type == html.ElementNode && !unseen(c) {
					switch c.Data {
					case "input", "textarea", "select":
						typ := strings.ToLower(attr(c, "type"))
						switch typ {
						case "hidden":
						case "submit", "button", "image":
							if button == "" {
								button = attr(c, "value")
							}
						default:
							name := labels[attr(c, "id")]
							if name == "" && strings.Contains(strings.ToLower(attr(c, "class")+" "+attr(c, "name")), "captcha") {
								name = "captcha"
							}
							for _, k := range []string{"aria-label", "placeholder", "title", "name"} {
								if name == "" {
									name = strings.TrimSpace(attr(c, k))
								}
							}
							if name != "" && len(fields) < 12 {
								fields = append(fields, name)
							}
						}
					case "button":
						if button == "" {
							button = strings.Join(strings.Fields(nodeText(c)), " ")
						}
					}
				}
				for k := c.FirstChild; k != nil; k = k.NextSibling {
					inner(k)
				}
			}
			inner(n)
			if len(fields) > 0 {
				line := "fields: " + strings.Join(fields, ", ")
				if attr(n, "role") == "search" {
					line = "search form; " + line
				}
				if button != "" {
					line += "; button: " + button
				}
				out = append(out, line)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return out
}

// extractAlternates lists the language versions the page declares by hreflang.
func extractAlternates(doc *html.Node) []string {
	var out []string
	seen := map[string]bool{}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "link" && strings.EqualFold(attr(n, "rel"), "alternate") {
			lang, href := strings.ToLower(strings.TrimSpace(attr(n, "hreflang"))), strings.TrimSpace(attr(n, "href"))
			if lang != "" && lang != "x-default" && href != "" && !seen[lang] && len(out) < 12 {
				seen[lang] = true
				out = append(out, lang+": "+href)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return out
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

var skipText = map[string]bool{
	"script": true, "style": true, "noscript": true, "svg": true, "template": true,
	"nav": true, "header": true, "footer": true, "form": true, "iframe": true, "head": true,
}

func extractText(doc *html.Node) (string, []string) { return extract(doc, false) }

// extractTextWithAlts adds the text of each described image as "[image: alt]".
// The AI reads only text: on leadeur.eu (2026-11-30) it wrote that no client
// was named on the home page, which shows fourteen client logos, each with its
// name in the alt text. Kept out of extractText, whose words feed the
// duplicate and short text measures.
func extractTextWithAlts(doc *html.Node) (string, []string) { return extract(doc, true) }

func extract(doc *html.Node, alts bool) (string, []string) {
	var b strings.Builder
	var headings []string
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if skipText[n.Data] || unseen(n) {
				return
			}
			if len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '4' {
				t := strings.Join(strings.Fields(nodeText(n)), " ")
				if t != "" && len(headings) < 40 {
					headings = append(headings, strings.ToUpper(n.Data)+" "+t)
				}
			}
			if alts && n.Data == "img" {
				if a := strings.Join(strings.Fields(attr(n, "alt")), " "); a != "" {
					b.WriteString("[image: " + a + "] ")
				}
			}
		}
		if n.Type == html.TextNode {
			if t := strings.TrimSpace(n.Data); t != "" {
				b.WriteString(t)
				b.WriteByte(' ')
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return strings.Join(strings.Fields(b.String()), " "), headings
}

// codeElements hold code or markup, never text a visitor reads.
var codeElements = map[string]bool{"script": true, "style": true, "noscript": true, "template": true, "svg": true}

// unseen reports an element whose text a visitor does not read as page text:
// code, or a copy kept hidden (inactive tab panels, aria-hidden duplicates).
func unseen(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if codeElements[n.Data] {
		return true
	}
	for _, a := range n.Attr {
		if a.Key == "hidden" || (a.Key == "aria-hidden" && a.Val == "true") {
			return true
		}
	}
	return false
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if unseen(n) {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// BuildEvidence numbers the facts the AI may rely on: E1, E2... issueText gives
// the name and the description of an issue type, so the AI knows exactly what
// each check measures.
func BuildEvidence(site SiteFacts, pages []PageFacts, issues []IssueSummary, issueText func(string) (string, string)) []EvidenceEntry {
	var out []EvidenceEntry
	add := func(label string, data interface{}) {
		out = append(out, EvidenceEntry{ID: fmt.Sprintf("E%d", len(out)+1), Label: label, Data: data})
	}

	add("Crawl coverage", map[string]interface{}{
		"pages_crawled": site.PagesCrawled, "crawl_limit": site.CrawlLimit, "limit_reached": site.LimitReached,
		"robots_txt_found": site.RobotstxtExists, "sitemap_found": site.SitemapExists,
		"pages_blocked_by_robots_txt": site.BlockedByRobots, "noindex_pages": site.Noindex,
	})
	if site.Excluded > 0 {
		add("Addresses left out at the site owner's request", map[string]interface{}{
			"excluded_addresses": site.Excluded,
			"note":               "These addresses (for example the blog) were not read on purpose. Their absence is not a finding.",
		})
	}
	for i, p := range pages {
		label := "Key page: " + p.URL
		if i == 0 {
			label = "Home page: " + p.URL
		}
		data := map[string]interface{}{
			"title": p.Title, "meta_description": p.Description, "h1": p.H1,
			"word_count_whole_html_including_menus_and_footer": p.Words,
			"language_declared": p.Lang, "click_depth": p.Depth, "internal_links_to_it": p.Inlinks,
			"headings":                    p.Headings,
			"buttons_and_calls_to_action": p.Actions,
			"phone_and_email_links":       p.Contacts,
			"forms_shown":                 p.Forms,
		}
		if len(p.Alternates) > 0 {
			data["other_language_versions_declared"] = p.Alternates
		}
		if i == 0 {
			data["footer_text"] = p.Footer
		}
		limit := 350
		if i == 0 {
			limit = 1500
		}
		words := strings.Fields(p.Text)
		if len(words) > limit {
			words = words[:limit]
		}
		data["main_text_excerpt_without_menus_and_footer"] = strings.Join(words, " ")
		add(label, data)
	}
	var measured []map[string]interface{}
	for _, is := range issues {
		name, what := issueText(is.Type)
		m := map[string]interface{}{
			"issue": name, "what_it_checks": what, "priority": []string{"", "critical", "alert", "warning"}[clamp(is.Priority, 1, 3)],
			"pages_affected": is.Pages, "examples": is.Examples,
		}
		if len(is.Context) > 0 {
			m["examples_explained"] = is.Context
		}
		if from := linkedFrom(is.List, 5, 3); len(from) > 0 {
			m["examples_linked_from"] = from
		}
		measured = append(measured, m)
	}
	add("Technical issues measured by the crawler", measured)
	return out
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// canonicalContext says, for a few pages canonicalized to another language,
// which language points to which: without it the AI guessed the direction and
// wrote that French pages pointed abroad when the reverse was true
// (bigneurons.com, audit 23).
func (r *CrawlReader) canonicalContext(crawlID int64, limit int) ([]string, [][2]string) {
	rows, err := r.DB.Query(`
		SELECT a.url, a.lang, b.url, b.lang
		FROM issues
		INNER JOIN issue_types ON issue_types.id = issues.issue_type_id
		INNER JOIN pagereports AS a ON a.id = issues.pagereport_id
		INNER JOIN pagereports AS b ON b.crawl_id = a.crawl_id AND b.url = a.canonical
		WHERE issues.crawl_id = ? AND issue_types.type = "ERROR_CANONICAL_OTHER_LANGUAGE"
		ORDER BY a.depth ASC, a.url ASC
		LIMIT ?`, crawlID, 200)
	if err != nil {
		return nil, nil
	}
	defer rows.Close()
	var out []string
	var langs [][2]string
	for rows.Next() {
		var u, l, c, cl string
		if rows.Scan(&u, &l, &c, &cl) == nil {
			if len(out) < limit {
				out = append(out, canonicalLine(u, l, c, cl))
			}
			langs = append(langs, [2]string{l, cl})
		}
	}
	return out, langs
}

func canonicalLine(page, lang, canonical, canonicalLang string) string {
	return fmt.Sprintf("%s (written in %s) names as its canonical %s (written in %s)", page, lang, canonical, canonicalLang)
}
