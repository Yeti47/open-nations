package ui

// Command is the u16 stored at menu-event +0x0B by the original. It is not a
// panel-factory id; command routing translates between those namespaces.
type Command uint16

const (
	CommandInformation  Command = 0
	CommandCityStats    Command = 1
	CommandResearch     Command = 2
	CommandHistory      Command = 3
	CommandTraining     Command = 4
	CommandResources    Command = 5
	CommandResidents    Command = 6
	CommandMotivation   Command = 7
	CommandBuildings    Command = 8
	CommandSell         Command = 9
	CommandBuy          Command = 10
	CommandTrade        Command = 11
	CommandDiplomacy    Command = 12
	CommandProduction   Command = 13
	CommandBuildingInfo Command = 14
)

// MenuEntry is one visible button in the original's context-sensitive command
// strip. Enabled is separate from visibility: the original can construct every
// button and then disable all of them.
type MenuEntry struct {
	Sprite  string
	Label   string
	Command Command
	Enabled bool
}

const (
	// The original starts at parent-local (12,300) and advances X by 28.
	// The original establish that the third and fourth coordinates are X
	// and Y respectively.
	CommandStripX = PanelX + 12
	CommandStripY = 300
	CommandStride = 28
	CommandSize   = 30
)

// CommandAt hit-tests the original horizontal command strip. Button rectangles
// are 30x30 even though their anchors are 28 pixels apart.
func CommandAt(entries []MenuEntry, left, top, x, y int) int {
	if y < top || y >= top+CommandSize {
		return -1
	}
	for i := range entries {
		x0 := left + i*CommandStride
		if x >= x0 && x < x0+CommandSize {
			return i
		}
	}
	return -1
}

// Activate returns the command for an enabled button. Disabled and
// out-of-range buttons produce no command, matching the original dispatch.
func Activate(entries []MenuEntry, button int) (Command, bool) {
	if button < 0 || button >= len(entries) || !entries[button].Enabled {
		return 0, false
	}
	return entries[button].Command, true
}
