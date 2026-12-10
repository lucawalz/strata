package lifecycle

import (
	"regexp"
	"strings"
	"time"
)

var approvedMarker = regexp.MustCompile(`^<!-- strata:approved (sha256:[0-9a-f]{64}) -->$`)

type QueueComment struct {
	AuthorLogin string    `json:"author"`
	Body        string    `json:"body"`
	CreatedAt   time.Time `json:"created_at"`
}

type QueueIssue struct {
	Number    int            `json:"number"`
	Title     string         `json:"title"`
	Body      string         `json:"body"`
	Comments  []QueueComment `json:"comments"`
	HasOpenPR bool           `json:"has_open_pr"`
}

func newestMarker(comments []QueueComment, botLogin string) (hash string, at time.Time, found bool) {
	for _, c := range comments {
		if c.AuthorLogin != botLogin {
			continue
		}
		firstLine, _, _ := strings.Cut(c.Body, "\n")
		m := approvedMarker.FindStringSubmatch(strings.TrimRight(firstLine, "\r"))
		if m == nil || (found && c.CreatedAt.Before(at)) {
			continue
		}
		hash, at, found = m[1], c.CreatedAt, true
	}
	return hash, at, found
}

func Pick(issues []QueueIssue, botLogin string) (next int, refused []int) {
	var nextAt time.Time
	for _, issue := range issues {
		if issue.HasOpenPR {
			continue
		}
		hash, at, found := newestMarker(issue.Comments, botLogin)
		if !found {
			continue
		}
		if hash != SnapshotHash(issue.Title, issue.Body) {
			refused = append(refused, issue.Number)
			continue
		}
		if next == 0 || at.Before(nextAt) || (at.Equal(nextAt) && issue.Number < next) {
			next, nextAt = issue.Number, at
		}
	}
	return next, refused
}
