package ui

// PanelID is the original panel-factory index, not a menu command. Only
// the IDs used by M3 routing are named here.
type PanelID int

const (
	PanelNone     PanelID = -1
	PanelUnitInfo PanelID = 0
	// PanelGroupInfo is panel 2 (event 0x10, draw): the icons of a selection
	// that is not exactly one object.
	PanelGroupInfo PanelID = 2
	// PanelBuildingInfo is panel 1 (event 0x0F). The port also shows
	// panel 15 (construction site, event 0x31) under this id;
	// ui.BuildingInfo carries which of the two it is.
	PanelBuildingInfo PanelID = 1
	PanelCityStats    PanelID = 3
	PanelResearch     PanelID = 4
	PanelHistory      PanelID = 5
	PanelBuild        PanelID = 6
	PanelTraining     PanelID = 7
	PanelMotivation   PanelID = 8
	PanelResidents    PanelID = 9
	PanelResources    PanelID = 10
	PanelSell         PanelID = 11
	PanelBuy          PanelID = 12
	PanelTrade        PanelID = 13
	PanelDiplomacy    PanelID = 14
	PanelProduction   PanelID = 16
	PanelObjectInfo   PanelID = 17
	// PanelBuildingOverview is panel 18 (menu command 14 GEBAEUDEINFO,
	// event 0x44, draw), not the selected building's info.
	PanelBuildingOverview PanelID = 18
)

// CommandRoute preserves the original panel-state envelope. RulesPending means
// M3 can route/report the command but cannot construct its city/gameplay payload
// without faking M5 rules.
type CommandRoute struct {
	Panel        PanelID
	EventType    byte
	RulesPending bool
}

// RouteCommand maps menu commands to panel-state events. kind is the selected
// object kind for CommandInformation and is ignored by other commands.
func RouteCommand(command Command, kind uint8) CommandRoute {
	switch command {
	case CommandInformation:
		switch kind {
		case 0:
			return CommandRoute{Panel: PanelUnitInfo, EventType: 0x0E}
		case 2:
			return CommandRoute{Panel: PanelObjectInfo, EventType: 0x3E}
		default:
			// The building info (0x0F, panel 1); a site gets the site info (0x31,
			// panel 15), which cmd/game decides from the building state.
			return CommandRoute{Panel: PanelBuildingInfo, EventType: 0x0F}
		}
	case CommandCityStats:
		// Read-only: the 0x11 payload is rebuilt from the decoded city
		// (NewCityStats). Slider changes are M5 mutations and not wired.
		return CommandRoute{Panel: PanelCityStats, EventType: 0x11}
	case CommandResearch:
		// The original builds 0x12 for a selected finished Laboratory; start
		// (0x09) and stop (0x0B) are M5 mutations and not wired yet.
		return CommandRoute{Panel: PanelResearch, EventType: 0x12}
	case CommandHistory:
		// builds 0x37 inline for a selected finished Laboratory.
		return CommandRoute{Panel: PanelHistory, EventType: 0x37}
	case CommandTraining:
		return CommandRoute{Panel: PanelTraining, EventType: 0x0A} // The original
	case CommandResources:
		// The original menu command 5 builds 0x22 inline (NewDepot).
		return CommandRoute{Panel: PanelResources, EventType: 0x22}
	case CommandResidents:
		return CommandRoute{Panel: PanelResidents, EventType: 0x23} // The original
	case CommandMotivation:
		return CommandRoute{Panel: PanelMotivation, EventType: 0x32} // The original
	case CommandBuildings:
		return CommandRoute{Panel: PanelBuild, EventType: 0x0C}
	case CommandSell:
		return CommandRoute{Panel: PanelSell, EventType: 0x34}
	case CommandBuy:
		return CommandRoute{Panel: PanelBuy, EventType: 0x33}
	case CommandTrade:
		return CommandRoute{Panel: PanelTrade, EventType: 0x35} // The original
	case CommandDiplomacy:
		return CommandRoute{Panel: PanelDiplomacy, EventType: 0x25} // The original
	case CommandProduction:
		return CommandRoute{Panel: PanelProduction, EventType: 0x39} // The original
	case CommandBuildingInfo:
		return CommandRoute{Panel: PanelBuildingOverview, EventType: 0x44} // The original case 0x0E
	default:
		return CommandRoute{Panel: PanelNone, RulesPending: true}
	}
}
