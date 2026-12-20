package script

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestOfficesPack plays the offices example for each faction in a save whose
// human city has a Town hall and a School: without the pack's research
// neither the building nor its resident is offered; once it is done the
// building is placed and built, the School trains its resident, the resident
// moves in (the building becomes finished), and from then on every 299th
// tick the script pays the owner.
func TestOfficesPack(t *testing.T) {
	for _, c := range []struct {
		save           string
		player         int32
		building, unit string
		research       string
		pay            int32
	}{
		{"SAVEGAME.000", 0, "offices.massage_parlor", "offices.masseuse", "offices.massage", 10},
		{"SAVEGAME.001", 1, "offices.office", "offices.clerk", "offices.bookkeeping", 8},
		{"SAVEGAME.031", 2, "offices.blackmarket", "offices.fence", "offices.smuggling", 12},
	} {
		t.Run(c.building, func(t *testing.T) {
			res, err := applyPacks(t, filepath.Join(testdata.Root(), "content-packs"), "offices")
			if err != nil {
				t.Fatal(err)
			}
			prog, err := Load(res)
			if err != nil {
				t.Fatal(err)
			}
			s, err := assets.LoadSavegame(testdata.EN("Savegames", c.save))
			if err != nil {
				t.Skipf("%s: %v", c.save, err)
			}
			tiles, err := assets.LoadGlobalTiles(testdata.EN("Data"))
			if err != nil {
				t.Fatal(err)
			}
			idb := map[int32]*assets.InfoTable{}
			for i, it := range res.IDB {
				idb[int32(i)] = it
			}
			w := sim.NewWorld(s, tiles)
			w.SetResearchTables(idb, res.ODB)
			w.SetWeapons(res.WDB)
			w.OnMessage = func(sim.Message) {}
			h, err := prog.NewHost(w, nil)
			if err != nil {
				t.Fatal(err)
			}
			w.SetScripts(h)

			names := res.Names()
			layer, bslot, _ := names.ObjectByID(c.building)
			_, uslot, _ := names.ObjectByID(c.unit)
			if o, ok := res.ODB.At(layer, bslot); !ok {
				t.Fatalf("%s is not in the merged table", c.building)
			} else if bank, _ := res.ODB.At(layer, o.Extends); bank.Flags&assets.FlagUnique == 0 || o.Flags&assets.FlagUnique != 0 {
				t.Errorf("%s flags %#x (base %#x): want the base's one-per-city bit cleared", c.building, o.Flags, bank.Flags)
			}
			p, _ := s.PlayerByID(int(c.player))
			city, _ := p.ActiveCity()
			var th, school sim.ScriptEntity
			for _, e := range w.ScriptEntities(1, c.player, layer, assets.SlotTownHall) {
				if e.City == city.ID {
					th = e
				}
			}
			for _, e := range w.ScriptEntities(1, c.player, layer, 55) {
				if e.City == city.ID && e.State == assets.BuildingFinished {
					school = e
				}
			}
			if th.ID == 0 || school.ID == 0 {
				t.Fatalf("no Town hall or School in city %d", city.ID)
			}
			place := func() uint16 {
				for r := 3; r < 16; r++ {
					for dx := -r; dx <= r; dx++ {
						for _, dy := range []int{-r, r} {
							if id, ok := w.PlaceBuilding(int(c.player), bslot, th.X+dx, th.Y+dy); ok {
								return id
							}
						}
					}
				}
				return 0
			}
			if id := place(); id != 0 {
				t.Fatalf("placed %s (%d) before %s", c.building, id, c.research)
			}
			if n := w.OrderTraining(school.ID, uslot); n != sim.TrainNoResearch {
				t.Fatalf("training %s before %s: %d, want %d", c.unit, c.research, n, sim.TrainNoResearch)
			}
			fac, rid, ok := names.ResearchByID(c.research)
			if !ok || fac != int(c.player) {
				t.Fatalf("research %s: faction %d, id %d, %v", c.research, fac, rid, ok)
			}
			*p.ResearchRef(rid) = assets.ResearchEntry{Flag: 1, Progress: 60}
			site := place()
			if site == 0 {
				t.Fatal("no room for the building")
			}
			if n := w.OrderTraining(school.ID, uslot); n != sim.TrainOK && n != sim.TrainNoResources {
				t.Fatalf("OrderTraining: %d", n)
			}

			staffed := func() bool {
				b, ok := w.ScriptEntityOf(site)
				if !ok || b.State != assets.BuildingFinished {
					return false
				}
				for _, id := range b.Occupants {
					if u, ok := w.ScriptEntityOf(id); ok && u.Slot == uslot {
						return true
					}
				}
				return false
			}
			// A few thousand ticks build it and train the resident; the
			// campaign saves' AI waves come much later.
			for i := 0; i < 8000 && !staffed(); i++ {
				w.Step()
			}
			if !staffed() {
				b, _ := w.ScriptEntityOf(site)
				ci, _ := w.ConstructionInfo(site)
				t.Fatalf("not staffed at tick %d: state %d, occupants %v, construction %+v, residents %d",
					w.Tick(), b.State, b.Occupants, ci, len(w.ScriptEntities(0, c.player, layer, uslot)))
			}

			// The next two pay ticks each add exactly the pay (the income tick
			// runs on its own phase).
			gold := func() int32 { sp, _ := w.ScriptPlayerOf(c.player); return sp.Gold }
			paid := 0
			for paid < 2 {
				before := gold()
				w.Step()
				if w.Tick()%299 != 0 {
					continue
				}
				if d := gold() - before; d != c.pay {
					t.Fatalf("tick %d: gold %+d, want %+d", w.Tick(), d, c.pay)
				}
				// The finances panel's other earnings: one pay per period.
				b, _ := w.ScriptEntityOf(site)
				cs, _ := p.CityByID(b.City)
				if got, shown := w.CityEarnings(cs); !shown || got != c.pay {
					t.Fatalf("tick %d: city earnings %d (shown %v), want %d", w.Tick(), got, shown, c.pay)
				}
				paid++
			}
		})
	}
}
