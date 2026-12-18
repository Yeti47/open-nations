package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestDispatcherMatchesCity checks the decoded job dispatchers against the
// city block on every save: city +0x04 is the dispatcher's task id (and -1
// without one), every request names a kind-1 building and every job-list
// entry an existing entity; list 1 holds buildings, list 3 resource objects.
func TestDispatcherMatchesCity(t *testing.T) {
	ref := testdata.EN()
	odb, err := LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	paths, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("original saves not present")
	}
	seen := 0
	for _, path := range paths {
		s, err := LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatal(err)
		}
		disp := map[int32]int32{} // city id -> task id
		for _, st := range s.Scheduler.Tasks {
			if st.Type != TaskDispatcher {
				continue
			}
			seen++
			disp[st.City] = st.ID
			for _, r := range st.Dispatcher.Requests {
				if e, ok := s.EntityByID(uint16(r[1])); !ok || e.Kind != 1 {
					t.Errorf("%s: request %v is not a building", filepath.Base(path), r)
				}
			}
			for k, l := range st.Dispatcher.Jobs {
				for _, id := range l {
					e, ok := s.EntityByID(uint16(id))
					if !ok || (k == 1 && e.Kind != 1) || (k == 3 && e.Kind != 2) {
						t.Errorf("%s: job list %d entry %d (kind %d, ok %v)", filepath.Base(path), k, id, e.Kind, ok)
					}
				}
			}
		}
		for _, p := range s.Players {
			for _, c := range p.Cities {
				want, ok := disp[c.ID]
				if !ok {
					want = -1
				}
				if c.TaskRefs[0] != want {
					t.Errorf("%s %s: city +0x04 task %d, dispatcher %d", filepath.Base(path), c.Name, c.TaskRefs[0], want)
				}
			}
		}
	}
	if seen == 0 {
		t.Fatal("no dispatcher in the saves")
	}
}

// TestBuildingListsMatchDispatcher: every building's wanted-materials list
// (+0xC8) has exactly as many entries as the building has in the city
// dispatcher's job lists 1 and 2 (pops one per carry job), and its worker
// list (+0xBC) holds exactly the units naming it as workplace (+0x7C). (In
// the mission start state that can be one more than +0xB4.)
func TestBuildingListsMatchDispatcher(t *testing.T) {
	ref := testdata.EN()
	odb, err := LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	paths, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("original saves not present")
	}
	buildings, wanted := 0, 0
	for _, path := range paths {
		s, err := LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatal(err)
		}
		jobs := map[uint32]int{}
		for _, st := range s.Scheduler.Tasks {
			if st.Type != TaskDispatcher {
				continue
			}
			for _, l := range st.Dispatcher.Jobs[0:3] { // list 0: unit training inputs
				for _, id := range l {
					jobs[id]++
				}
			}
		}
		// A job that gave a Transporter a wanted input and the pending pickup
		// at once removed two list entries for one job.
		both := map[uint32]int{}
		for _, st := range s.Scheduler.Tasks {
			for r := st.Record; r != nil; r = r.Child {
				if r.Type != 0x05 {
					continue
				}
				dest, collect, cargo := int32(r.U32(8)), int32(r.U32(20)), int32(r.U32(24))
				if collect != -1 && cargo != -1 {
					both[uint32(dest)]++
				}
			}
		}
		workplace := map[int32]int{}
		for _, e := range s.Entities {
			if e.Kind == 0 && e.BodyDecoded && e.Unit.Workplace != -1 {
				workplace[e.Unit.Workplace]++
			}
		}
		for _, e := range s.Entities {
			if e.Kind != 1 || !e.BodyDecoded {
				continue
			}
			buildings++
			wanted += len(e.Wanted)
			// Wanted inputs (+0xC4) and pending pickups (+0xD0, production
			// completion) each hold one job. A combined carry leaves one
			// entry more than the lists hold; once both lists are empty
			// (+0xCC + +0xD8 == 0) the dispatcher's next pass drops it, so
			// then fewer entries remain (SAVEGAME.025 Maggotist 178: carry
			// 77652, no entry left; 029 keeps its one).
			n, j := len(e.Wanted)+len(e.Pickup), jobs[uint32(e.ID)]
			dropped := n == 0 && j < both[uint32(e.ID)]
			if !dropped && n+both[uint32(e.ID)] != j {
				t.Errorf("%s building %d: %d wanted + %d pickups + %d combined carries, %d job entries", filepath.Base(path), e.ID,
					len(e.Wanted), len(e.Pickup), both[uint32(e.ID)], jobs[uint32(e.ID)])
			}
			if len(e.WorkerList) != workplace[int32(e.ID)] {
				t.Errorf("%s building %d: worker list %d, %d units work there", filepath.Base(path), e.ID, len(e.WorkerList), workplace[int32(e.ID)])
			}
		}
	}
	if buildings == 0 || wanted == 0 {
		t.Fatalf("checked %d buildings, %d wanted entries", buildings, wanted)
	}
}
