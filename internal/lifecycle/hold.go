package lifecycle

import (
	"encoding/json"
	"fmt"
	"slices"
)

const (
	HoldLabel      = "do-not-merge/hold"
	eventLabeled   = "labeled"
	eventUnlabeled = "unlabeled"
)

type TimelineEvent struct {
	Event   string
	Label   string
	ActorID int64
}

func (e *TimelineEvent) UnmarshalJSON(data []byte) error {
	var raw struct {
		Event string `json:"event"`
		Label struct {
			Name string `json:"name"`
		} `json:"label"`
		Actor struct {
			ID int64 `json:"id"`
		} `json:"actor"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*e = TimelineEvent{Event: raw.Event, Label: raw.Label.Name, ActorID: raw.Actor.ID}
	return nil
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
		if e.Label != HoldLabel || (e.Event != eventLabeled && e.Event != eventUnlabeled) {
			continue
		}
		if e.Event == eventUnlabeled && e.ActorID != ownerID {
			return true, fmt.Sprintf("label %s was removed by actor %d, not the owner", HoldLabel, e.ActorID)
		}
		return false, ""
	}
	return false, ""
}
