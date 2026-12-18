package ui

import "testing"

func TestCommandPanelNamespacesStayDistinct(t *testing.T) {
	for _, tc := range []struct {
		command Command
		kind    uint8
		panel   PanelID
		event   byte
	}{
		{CommandInformation, 0, PanelUnitInfo, 0x0E},
		{CommandInformation, 2, PanelObjectInfo, 0x3E},
		{CommandBuildings, 0, PanelBuild, 0x0C},
		{CommandTraining, 1, PanelTraining, 0x0A},
		{CommandInformation, 1, PanelBuildingInfo, 0x0F},
		{CommandBuildingInfo, 0, PanelBuildingOverview, 0x44},
	} {
		got := RouteCommand(tc.command, tc.kind)
		if got.Panel != tc.panel || got.EventType != tc.event {
			t.Errorf("RouteCommand(%d,%d) = %+v", tc.command, tc.kind, got)
		}
	}
}
