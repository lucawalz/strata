package lifecycle

import (
	"fmt"
	"slices"
)

const (
	HoldLabel      = "do-not-merge/hold"
	eventLabeled   = "labeled"
	eventUnlabeled = "unlabeled"
)

type Label struct {
	Name string `json:"name"`
}

type Actor struct {
	ID int64 `json:"id"`
}

type TimelineEvent struct {
	Event string `json:"event"`
	Label Label  `json:"label"`
	Actor Actor  `json:"actor"`
}

func HoldActive(labels []string, timeline []TimelineEvent, ownerID int64) (bool, string) {
	if slices.Contains(labels, HoldLabel) {
		return true, fmt.Sprintf("label %s is set", HoldLabel)
	}
	if ownerID == 0 {
		return false, ""
	}
	for i := len(timeline) - 1; i >= 0; i-- {
		e := timeline[i]
		if e.Label.Name != HoldLabel || (e.Event != eventLabeled && e.Event != eventUnlabeled) {
			continue
		}
		if e.Event == eventUnlabeled && e.Actor.ID != ownerID {
			return true, fmt.Sprintf("label %s was removed by actor %d, not the owner", HoldLabel, e.Actor.ID)
		}
		return false, ""
	}
	return false, ""
}
