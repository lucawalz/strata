package lifecycle

import "testing"

const owner = 42

func TestDecide(t *testing.T) {
	issue, pr := Target{}, Target{IsPullRequest: true}
	user := func(body string) Comment { return Comment{Body: body, SenderID: owner, SenderType: "User"} }
	cases := []struct {
		name string
		c    Comment
		t    Target
		want Verb
	}{
		{"approve issue", user("@strata approve"), issue, VerbApprove},
		{"approve pr", user("@strata approve"), pr, VerbApprovePR},
		{"hold issue", user("@strata hold"), issue, VerbHold},
		{"hold pr", user("@strata hold"), pr, VerbHold},
		{"close issue", user("@strata close"), issue, VerbClose},
		{"close pr", user("@strata close"), pr, VerbClose},
		{"unknown verb", user("@strata frobnicate"), issue, VerbUsage},
		{"no verb", user("@strata"), issue, VerbUsage},
		{"trailing words", user("@strata approve now"), issue, VerbUsage},
		{"other id", Comment{Body: "@strata approve", SenderID: 7, SenderType: "User"}, issue, VerbNone},
		{"bot", Comment{Body: "@strata approve", SenderID: owner, SenderType: "Bot"}, issue, VerbNone},
		{"via app", Comment{Body: "@strata approve", SenderID: owner, SenderType: "User", ViaApp: true}, issue, VerbNone},
		{"second line", user("hello\n@strata approve"), issue, VerbNone},
		{"quoted", user("> @strata approve"), issue, VerbNone},
		{"leading spaces and case", user("  @Strata Approve"), issue, VerbApprove},
		{"first line only", user("@strata hold\n@strata close"), issue, VerbHold},
		{"empty", user(""), issue, VerbNone},
		{"other mention", user("@stratafoo approve"), issue, VerbNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Decide(tc.c, tc.t, owner); got != tc.want {
				t.Errorf("got %s want %s", got, tc.want)
			}
		})
	}
}

func TestSnapshotHash(t *testing.T) {
	const want = "sha256:62af73f31285b48188f85d5585afb5b21130f1db5e6cf20bf57bea647b877c45"
	if got := SnapshotHash("Title", "line one\nline two"); got != want {
		t.Errorf("got %s", got)
	}
	if SnapshotHash("Title", "a\r\nb") != SnapshotHash("Title", "a\nb") {
		t.Error("line endings change the hash")
	}
	if SnapshotHash("Title", "a") == SnapshotHash("Other", "a") {
		t.Error("title change keeps the hash")
	}
}

func TestApprovalMarker(t *testing.T) {
	if got := ApprovalMarker("sha256:ab"); got != "<!-- strata:approved sha256:ab -->" {
		t.Errorf("got %s", got)
	}
}
