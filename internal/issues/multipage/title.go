package multipage

import (
	"github.com/stjudewashere/seonaut/internal/issues/errors"
	"github.com/stjudewashere/seonaut/internal/models"
)

// Creates a MultipageIssueReporter object that contains the SQL query to check for pages with identical titles.
// It considers factors such as the HTTP status code, media type and whether they are canonical or not.
// The http and https copies of one page are one page here: on leadeur.eu
// (2026-11-30) the site answered on both schemes, every page "shared" its title
// with its own http copy, and the report advised rewriting titles that were
// already distinct. That copy is reported as "Pages en HTTP".
func (sr *SqlReporter) DuplicatedTitleReporter(c *models.Crawl) *models.MultipageIssueReporter {
	query := `
		SELECT
			y.id
		FROM pagereports y
		INNER JOIN (
			SELECT
				title,
				lang,
				count(*) AS c
			FROM pagereports
			WHERE crawl_id = ? AND media_type = "text/html" AND status_code >= 200
			AND status_code < 300 AND (canonical = "" OR canonical = url) AND crawled = 1
			GROUP BY title, lang
			HAVING COUNT(DISTINCT SUBSTRING(url, LOCATE('://', url) + 3)) > 1
		) d 
		ON d.title = y.title AND d.lang = y.lang
		WHERE media_type = "text/html" AND length(y.title) > 0 AND crawl_id = ?
		AND status_code >= 200 AND status_code < 300 AND (canonical = "" OR canonical = url) AND crawled = 1`

	return &models.MultipageIssueReporter{
		Pstream:   sr.pageReportsQuery(query, c.Id, c.Id),
		ErrorType: errors.ErrorDuplicatedTitle,
	}
}
