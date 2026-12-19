package main

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestNetworkPanelsLeaveWorldAlone: in a network game a panel is one
// peer's view, so opening and refreshing every panel must leave the
// World's lockstep hash as it was. The city statistics panel used to
// store the finance caches (+0x494..+0x49C) and halted a two-player game
// out of sync.
func TestNetworkPanelsLeaveWorldAlone(t *testing.T) {
	g, w := researchGame(t)
	g.net = &netGame{}
	g.zoom, g.pressedTrainItem, g.pressedTrainOrder = 1, -1, -1
	g.pressedResident, g.pressedResRight, g.diplomacyTab = -1, -1, -1
	before, err := w.StateHash()
	if err != nil {
		t.Fatal(err)
	}
	selections := map[string][]assets.Entity{"laboratory": append([]assets.Entity(nil), g.selection...), "none": nil}
	for name, sel := range selections {
		g.setSelection(sel)
		for cmd := ui.CommandInformation; cmd <= ui.CommandBuildingInfo; cmd++ {
			g.routeCommand(cmd)
			g.refreshPanel(int32(g.player))
			if after, _ := w.StateHash(); after != before {
				t.Fatalf("%s: command %d (panel %d) changed the World", name, cmd, g.panel)
			}
		}
	}
}
