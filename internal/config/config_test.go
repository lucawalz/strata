package config

import (
	"reflect"
	"testing"
)

func TestLoadEmptyIsDefault(t *testing.T) {
	got, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Errorf("got %+v", got)
	}
}

func TestLoadKeepsOtherDefaults(t *testing.T) {
	got, err := Load([]byte("caps:\n  hard_max_chars: 9000\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := Default()
	want.Caps.HardMaxChars = 9000
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestLoadWorkerDefaults(t *testing.T) {
	got, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := Worker{Model: "claude-sonnet-5-5", MaxTurns: 40, TimeoutMinutes: 30}
	if got.Worker != want || got.OwnerID != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestLoadOwnerAndWorker(t *testing.T) {
	got, err := Load([]byte("owner_id: 123\nworker:\n  model: m\n  max_turns: 5\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := Worker{Model: "m", MaxTurns: 5, TimeoutMinutes: 30}
	if got.OwnerID != 123 || got.Worker != want {
		t.Errorf("got %+v", got)
	}
}

func TestLoadRejects(t *testing.T) {
	for name, raw := range map[string]string{
		"hard below target max": "caps:\n  hard_max_chars: 3000\n",
		"target min above max":  "caps:\n  target_min_chars: 4000\n",
		"unknown key":           "bogus: 1\n",
		"bad yaml":              "caps: [\n",
		"owner zero":            "owner_id: 0\n",
		"unknown worker key":    "worker:\n  bogus: 1\n",
		"zero max turns":        "worker:\n  max_turns: 0\n",
		"model with space":      "worker:\n  model: claude sonnet\n",
		"model with quote":      "worker:\n  model: claude\"x\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load([]byte(raw)); err == nil {
				t.Error("want error")
			}
		})
	}
}
