package lifecycle

import (
	"strings"
	"testing"
)

const (
	holdOwnerID int64 = 100
	holdBotID   int64 = 200
	holdOtherID int64 = 300
)

func holdEvent(event string, actor int64) TimelineEvent {
	return TimelineEvent{Event: event, Label: Label{Name: HoldLabel}, Actor: Actor{ID: actor}}
}

func TestHoldActive(t *testing.T) {
	held := []string{"bug", HoldLabel}
	cases := []struct {
		name     string
		labels   []string
		timeline []TimelineEvent
		ownerID  int64
		want     bool
		reason   string
	}{
		{"label present", held, []TimelineEvent{holdEvent("labeled", holdOwnerID)}, holdOwnerID, true, HoldLabel},
		{"absent and never set", []string{"bug"}, nil, holdOwnerID, false, ""},
		{"removed by owner", nil, []TimelineEvent{holdEvent("labeled", holdBotID), holdEvent("unlabeled", holdOwnerID)}, holdOwnerID, false, ""},
		{"removed by another actor", nil, []TimelineEvent{holdEvent("labeled", holdBotID), holdEvent("unlabeled", holdOtherID)}, holdOwnerID, true, "300"},
		{"owner removes then bot re-adds", held, []TimelineEvent{holdEvent("labeled", holdBotID), holdEvent("unlabeled", holdOwnerID), holdEvent("labeled", holdBotID)}, holdOwnerID, true, HoldLabel},
		{"bot re-adds then owner removes", nil, []TimelineEvent{holdEvent("labeled", holdBotID), holdEvent("unlabeled", holdOwnerID), holdEvent("labeled", holdBotID), holdEvent("unlabeled", holdOwnerID)}, holdOwnerID, false, ""},
		{"other labels ignored", nil, []TimelineEvent{{Event: "unlabeled", Label: Label{Name: "bug"}, Actor: Actor{ID: holdOtherID}}}, holdOwnerID, false, ""},
		{"unset owner judges label only", nil, []TimelineEvent{holdEvent("labeled", holdBotID), holdEvent("unlabeled", holdOtherID)}, 0, false, ""},
		{"unset owner with label", held, nil, 0, true, HoldLabel},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, reason := HoldActive(c.labels, c.timeline, c.ownerID)
			if got != c.want || (c.want && !strings.Contains(reason, c.reason)) || (!c.want && reason != "") {
				t.Fatalf("got %v %q, want %v containing %q", got, reason, c.want, c.reason)
			}
		})
	}
}
