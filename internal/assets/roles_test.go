package assets

import "testing"

// TestStandaloneLeavesRoleUnion: a standalone pack object (counts_as_base:
// false) keeps its role but is not in its ancestors' role unions; its own
// union and a plain clone's are unchanged.
func TestStandaloneLeavesRoleUnion(t *testing.T) {
	const bank = 49
	odb := NewODB([]ODBObject{
		{Layer: 1, Slot: bank, Kind: 1},
		{Layer: 1, Slot: 256, Kind: 1, Custom: true, Role: bank, Extends: bank, Standalone: true},
		{Layer: 1, Slot: 257, Kind: 1, Custom: true, Role: bank, Extends: bank},
		{Layer: 1, Slot: 258, Kind: 1, Custom: true, Role: bank, Extends: 256}, // below a standalone link
	})
	c := &CityState{}
	c.AddToSlot(256, 7)
	c.AddToSlot(257, 8)
	c.AddToSlot(258, 9)

	if odb.Role(256) != bank || !odb.Standalone(256) || odb.Standalone(257) || odb.Standalone(bank) {
		t.Fatal("role or standalone flag")
	}
	if got := odb.RoleList(c, bank); len(got) != 1 || got[0] != 8 {
		t.Errorf("bank union %v, want [8]", got)
	}
	if n := odb.RoleCount(c, bank); n != 1 {
		t.Errorf("bank count %d, want 1", n)
	}
	if id, ok := odb.RoleHead(c, bank); !ok || id != 8 {
		t.Errorf("bank head %d %v, want 8", id, ok)
	}
	if got := odb.RoleList(c, 256); len(got) != 2 || got[0] != 7 || got[1] != 9 {
		t.Errorf("standalone's own union %v, want [7 9]", got)
	}
	if odb.Descends(258, bank) || !odb.Descends(258, 256) {
		t.Error("a chain through a standalone link reaches only the standalone object")
	}
}

// TestUniqueRoot: a unique clone counts with its base, a standalone clone
// (and what extends it) only with itself.
func TestUniqueRoot(t *testing.T) {
	const bank = 49
	odb := NewODB([]ODBObject{
		{Layer: 1, Slot: bank, Kind: 1, Flags: FlagUnique},
		{Layer: 1, Slot: 256, Kind: 1, Custom: true, Role: bank, Extends: bank, Standalone: true, Flags: FlagUnique},
		{Layer: 1, Slot: 257, Kind: 1, Custom: true, Role: bank, Extends: bank, Flags: FlagUnique},
		{Layer: 1, Slot: 258, Kind: 1, Custom: true, Role: bank, Extends: 256, Flags: FlagUnique},
	})
	for slot, want := range map[int]int{bank: bank, 256: 256, 257: bank, 258: 256} {
		if got := odb.UniqueRoot(slot); got != want {
			t.Errorf("UniqueRoot(%d) = %d, want %d", slot, got, want)
		}
	}
	c := &CityState{}
	c.AddToSlot(bank, 7)
	if !odb.AlreadyBuilt(c, 257) || odb.AlreadyBuilt(c, 256) || odb.AlreadyBuilt(c, 258) {
		t.Error("a Bank blocks its plain clone only")
	}
	c = &CityState{}
	c.AddToSlot(258, 9)
	if !odb.AlreadyBuilt(c, 256) || odb.AlreadyBuilt(c, bank) || odb.AlreadyBuilt(c, 257) {
		t.Error("a clone below a standalone link blocks the standalone object only")
	}
}
