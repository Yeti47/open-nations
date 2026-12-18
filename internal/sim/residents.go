package sim

import "github.com/Yeti47/open-nations/internal/assets"

// SlotTransporter is the dv.odb slot of the Transporter; city +0x124 is its
// list (+0xB8 + 9*0x0C).
const SlotTransporter = 9

// aiUnitMode is the +0x48 value the original passes for AI-owned cities.
const aiUnitMode = 0x32

// IdleTransporters ports the filter, which rebuilds city +0x4D4 (count
// +0x4DC, the residents panel's "Avail. transp.") from the city's
// Transporter list. A unit counts when it is active (+0x34), its +0x48
// equals 0x32 for an AI owner and 0 otherwise, and either it has no
// target (+0x6C) and no task (+0x30), or it has no job (+0x78 == -1) and
// not both a target and a task whose +0x04 is below 1.
//
// [deviation] The original list is runtime state: the original rebuilds it
// every 50 ticks (only while city +0x04 is null) and the original removes
// units it dispatches. The port evaluates the rule when the panel is built.
func IdleTransporters(save *assets.Savegame, owner *assets.PlayerState, c *assets.CityState) int {
	if save == nil || c == nil {
		return 0
	}
	mode := int32(0)
	if owner != nil && owner.AI {
		mode = aiUnitMode
	}
	n := 0
	for _, id := range save.RoleTable.RoleList(c, SlotTransporter) {
		if id > 0xFFFF {
			continue
		}
		e, ok := save.EntityByID(uint16(id))
		if !ok || !e.BodyDecoded || e.Kind != 0 {
			continue
		}
		if transporterIdle(e.Unit, mode, func(id int32) int32 { return save.Scheduler.Overrides[id] }) {
			n++
		}
	}
	return n
}
