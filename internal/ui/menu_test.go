package ui

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

type testObjects map[[2]int]assets.ODBObject

func (o testObjects) At(layer, slot int) (assets.ODBObject, bool) {
	obj, ok := o[[2]int{layer, slot}]
	return obj, ok
}

func commands(entries []MenuEntry) []Command {
	out := make([]Command, len(entries))
	for i, e := range entries {
		out[i] = e.Command
	}
	return out
}

func equalCommands(a, b []Command) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestEmptySelectionMenu(t *testing.T) {
	got := MenuEntries(0, true, nil, nil, false, nil)
	want := []Command{CommandBuildings, CommandBuildingInfo, CommandResidents, CommandCityStats, CommandMotivation, CommandResources}
	if !equalCommands(commands(got), want) {
		t.Fatalf("empty menu = %v, want %v", commands(got), want)
	}
}

func TestSelectedBuildingMenu(t *testing.T) {
	objects := testObjects{{0, 0x2E}: {Layer: 0, Slot: 0x2E, Kind: 1, Flags: 1, Class: 0, ResearchID: -1, ProducerSlot: 40, ProductionID: -1}}
	selection := []assets.Entity{{Layer: 0, Slot: 0x2E}}
	got := MenuEntries(0, true, selection, objects, true, nil)
	want := []Command{CommandBuildings, CommandInformation, CommandResidents, CommandResearch, CommandHistory, CommandResources}
	if !equalCommands(commands(got), want) {
		t.Fatalf("building menu = %v, want %v", commands(got), want)
	}
}

func TestTrainingSpriteAndDisabledState(t *testing.T) {
	objects := testObjects{{0, 0x37}: {Layer: 0, Slot: 0x37, Kind: 1, Class: 5, ProductionID: -1}}
	selection := []assets.Entity{{Layer: 0, Slot: 0x37}}
	got := MenuEntries(0, false, selection, objects, false, nil)
	if len(got) != 3 || got[2].Sprite != "EINHEITENBAUEN" || got[2].Enabled {
		t.Fatalf("training entries = %+v", got)
	}
}

func TestMultipleSelectionHasOnlyInformation(t *testing.T) {
	got := MenuEntries(0, false, make([]assets.Entity, 2), nil, true, nil)
	if len(got) != 1 || got[0].Command != CommandInformation {
		t.Fatalf("multiple selection menu = %+v", got)
	}
}
