package sim

import (
	"crypto/sha256"
	"encoding/binary"
)

// StateHash is the lockstep desync check: a digest of the simulation state
// every peer must agree on after the same tick. It is the World written as
// a save (World.Marshal), with the view fields every client keeps for
// itself cleared, plus the unsaved simulation state: tick, the CRT rand()
// state, the mover count and the non-local fog planes.
//
// View fields are the ones the original keeps in each client's display
// objects, never read by the simulation: the drawn frame +0x1E4 and the
// display set +0xE0 / play state of units, animals and buildings (walk
// cadence on the frame clock, the Town hall's on-screen stage play of event
// 0x30). Resource props keep theirs: their display set and frame are the
// yield/growth stage the simulation writes and reads.
func (w *World) StateHash() ([32]byte, error) {
	s, err := w.syncedSave(false)
	if err != nil {
		return [32]byte{}, err
	}
	cp := append(s.Entities[:0:0], s.Entities...)
	for i := range cp {
		e := &cp[i]
		if e.Kind == 0 || e.Kind == 1 || e.Sub == subAnimal {
			e.Frame = 0
			e.Anim.Group, e.Anim.Playing, e.Anim.Repeats = 0, false, 0
		}
	}
	s.Entities = cp
	b, err := s.Marshal()
	if err != nil {
		return [32]byte{}, err
	}
	h := sha256.New()
	h.Write(b)
	var tail [8 * 3]byte
	binary.LittleEndian.PutUint64(tail[0:], uint64(w.tick))
	binary.LittleEndian.PutUint64(tail[8:], uint64(w.rng.state))
	binary.LittleEndian.PutUint64(tail[16:], uint64(len(w.order)))
	h.Write(tail[:])
	for p := range w.fog {
		for _, v := range w.fog[p] {
			h.Write([]byte{byte(v), byte(v >> 8)})
		}
	}
	// Content packs' custom-slot data, the cities' script earnings and the
	// script state; all empty, and so absent, without packs. [enhancement] content_packs, sim_scripts
	h.Write(appendCustomData(nil, w.save))
	h.Write(appendEarnings(nil, w.save))
	if w.scripts != nil {
		st := w.scripts.State()
		h.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(st))))
		h.Write(st)
	}
	var out [32]byte
	h.Sum(out[:0])
	return out, nil
}
