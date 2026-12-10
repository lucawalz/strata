package lifecycle

import (
	"reflect"
	"testing"
	"time"
)

const queueBot = "masonbot[bot]"

var queueEpoch = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func approvedBy(login string, issue QueueIssue, hours int) QueueComment {
	return QueueComment{AuthorLogin: login, Body: ApprovalMarker(SnapshotHash(issue.Title, issue.Body)), CreatedAt: queueEpoch.Add(time.Duration(hours) * time.Hour)}
}

func queueIssue(number int, hours int) QueueIssue {
	issue := QueueIssue{Number: number, Title: "t", Body: "b"}
	issue.Comments = []QueueComment{approvedBy(queueBot, issue, hours)}
	return issue
}

func TestPick(t *testing.T) {
	stale := queueIssue(5, 0)
	stale.Body = "edited"
	withPR := queueIssue(2, 0)
	withPR.HasOpenPR = true
	imitated := QueueIssue{Number: 7, Title: "t", Body: "b"}
	imitated.Comments = []QueueComment{approvedBy("owner", imitated, 0)}
	quoted := QueueIssue{Number: 8, Title: "t", Body: "b"}
	quoted.Comments = []QueueComment{{AuthorLogin: queueBot, Body: "text\n" + ApprovalMarker(SnapshotHash("t", "b")), CreatedAt: queueEpoch}}
	superseded := QueueIssue{Number: 9, Title: "t", Body: "b"}
	superseded.Comments = []QueueComment{
		{AuthorLogin: queueBot, Body: ApprovalMarker(SnapshotHash("t", "old")), CreatedAt: queueEpoch},
		approvedBy(queueBot, superseded, 1),
	}
	tie := queueIssue(3, 4)
	lowTie := queueIssue(1, 4)
	crlf := queueIssue(6, 9)
	crlf.Comments[0].Body += "\r\nmore"

	tests := []struct {
		name    string
		issues  []QueueIssue
		next    int
		refused []int
	}{
		{"empty", nil, 0, nil},
		{"oldest approval wins", []QueueIssue{queueIssue(4, 3), queueIssue(10, 2), queueIssue(11, 5)}, 10, nil},
		{"open pull request skipped", []QueueIssue{withPR, queueIssue(4, 3)}, 4, nil},
		{"stale hash refused not next", []QueueIssue{stale, queueIssue(4, 3)}, 4, []int{5}},
		{"other login ignored", []QueueIssue{imitated}, 0, nil},
		{"marker on later line ignored", []QueueIssue{quoted}, 0, nil},
		{"later marker supersedes", []QueueIssue{superseded}, 9, nil},
		{"identical timestamps lower number wins", []QueueIssue{tie, lowTie}, 1, nil},
		{"marker line with carriage return", []QueueIssue{crlf}, 6, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			next, refused := Pick(tc.issues, queueBot)
			if next != tc.next || !reflect.DeepEqual(refused, tc.refused) {
				t.Fatalf("Pick = %d, %v; want %d, %v", next, refused, tc.next, tc.refused)
			}
		})
	}
}
