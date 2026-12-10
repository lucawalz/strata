package lifecycle

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

type Verb string

const (
	VerbNone      Verb = "none"
	VerbApprove   Verb = "approve"
	VerbHold      Verb = "hold"
	VerbClose     Verb = "close"
	VerbUsage     Verb = "usage"
	VerbApprovePR Verb = "approve-pr"
)

const (
	mention        = "@strata"
	senderTypeUser = "User"
	hashPrefix     = "sha256:"
	markerFormat   = "<!-- strata:approved %s -->"
	verbFields     = 2
)

type Comment struct {
	Body       string
	SenderID   int64
	SenderType string
	ViaApp     bool
}

type Target struct {
	IsPullRequest bool
	Title, Body   string
}

func Decide(c Comment, t Target, ownerID int64) Verb {
	if c.SenderID != ownerID || c.SenderType != senderTypeUser || c.ViaApp {
		return VerbNone
	}
	firstLine, _, _ := strings.Cut(c.Body, "\n")
	fields := strings.Fields(firstLine)
	if len(fields) == 0 || !strings.EqualFold(fields[0], mention) {
		return VerbNone
	}
	if len(fields) != verbFields {
		return VerbUsage
	}
	switch strings.ToLower(fields[1]) {
	case "approve":
		if t.IsPullRequest {
			return VerbApprovePR
		}
		return VerbApprove
	case "hold":
		return VerbHold
	case "close":
		return VerbClose
	}
	return VerbUsage
}

func SnapshotHash(title, body string) string {
	sum := sha256.Sum256([]byte(title + "\n\n" + strings.ReplaceAll(body, "\r\n", "\n")))
	return hashPrefix + hex.EncodeToString(sum[:])
}

func ApprovalMarker(hash string) string {
	return fmt.Sprintf(markerFormat, hash)
}
