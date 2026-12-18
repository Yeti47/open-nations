package ui

import "github.com/Yeti47/open-nations/internal/assets"

// ObjectLookup is implemented by assets.ODB.
type ObjectLookup interface {
	At(layer, slot int) (assets.ODBObject, bool)
}

// MenuEntries reproduces the original's command visibility rules. active is
// second-object +0x1FD (Entity.DisplayActive, equal to BuildingState == 2 on
// every kind-1 building), which enables the building/trader action buttons.
// peace reports relation 3 between the local faction and another (nil:
// none); it enables a foreign Marketplace's sale/purchase buttons.
func MenuEntries(player int, canBuild bool, selection []assets.Entity, objects ObjectLookup, active bool, peace func(faction int) bool) []MenuEntry {
	entries := make([]MenuEntry, 0, 10)
	add := func(sprite string, command Command, enabled bool) {
		entries = append(entries, MenuEntry{Sprite: sprite, Label: sprite, Command: command, Enabled: enabled})
	}
	if canBuild {
		add("GEBAEUDEBAUEN", CommandBuildings, true)
	}
	if len(selection) == 0 {
		add("GEBAEUDEINFO", CommandBuildingInfo, true)
		add("BEWOHNER", CommandResidents, true)
		add("STADTSTATISTIK", CommandCityStats, true)
		add("MOTIVATION", CommandMotivation, true)
		add("ROHSTOFFE", CommandResources, true)
		return entries
	}

	add("INFO", CommandInformation, true)
	if len(selection) != 1 || objects == nil {
		return entries
	}
	e := selection[0]
	obj, ok := objects.At(e.Layer, e.Slot)
	if !ok {
		return entries
	}
	local := obj.Layer == player
	if local && obj.Kind == 1 {
		add("BEWOHNER", CommandResidents, true)
		switch obj.BehavesAs() {
		case 0x2A:
			add("DIPLOMATIE", CommandDiplomacy, active)
		case 0x2E:
			add("FORSCHUNG", CommandResearch, active)
			add("HISTORY", CommandHistory, active)
		}
		if obj.ProductionID != -1 {
			add("PRODUKTION", CommandProduction, active)
		}
	} else if local && obj.BehavesAs() == 0x1C {
		add("HANDEL", CommandTrade, active)
	}
	if local && obj.Class == 5 {
		sprite := "KAEMPFERBAUEN"
		if obj.BehavesAs() == 0x37 {
			sprite = "EINHEITENBAUEN"
		}
		add(sprite, CommandTraining, active)
	}
	if local && obj.Flags&1 != 0 {
		if obj.BehavesAs() == 0x28 {
			add("STADTSTATISTIK", CommandCityStats, true)
			add("MOTIVATION", CommandMotivation, true)
		}
		add("ROHSTOFFE", CommandResources, active)
	}
	if obj.BehavesAs() == 0x30 {
		// Shown for any owner; a foreign one needs relation 3 (peace).
		trade := active && (local || peace != nil && peace(obj.Layer))
		add("VERKAUF", CommandSell, trade)
		add("EINKAUF", CommandBuy, trade)
	}
	return entries
}
