package pack

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/Yeti47/open-nations/internal/assets"
)

// CityExtension is one city's custom-slot data: the lists of objects stored
// under custom slots and their queued training orders, by slot, and the
// gold sim scripts earned through it.
type CityExtension struct {
	Slots    map[string][]uint32 `json:"slots,omitempty"`
	Training map[string]int32    `json:"training,omitempty"`
	// Earnings is CityState.Earnings: [scheduler tick, gold] pairs.
	Earnings [][2]int64 `json:"earnings,omitempty"`
}

// ResearchExtension is one pack research entry of a player.
type ResearchExtension struct {
	Flag     uint8   `json:"flag"`
	Progress float32 `json:"progress"`
}

// PlayerExtension is one player's pack research, by research id.
type PlayerExtension struct {
	Research map[string]ResearchExtension `json:"research,omitempty"`
}

// Extension is what a save's fixed arrays cannot hold: cities keyed
// "owner/city" (player id, city +0x24 id) and players keyed by id.
type Extension struct {
	Cities  map[string]CityExtension   `json:"cities,omitempty"`
	Players map[string]PlayerExtension `json:"players,omitempty"`
	// Scripts is the sim scripts' state (stores and generators,
	// internal/script Host.State, canonical JSON).
	Scripts json.RawMessage `json:"scripts,omitempty"`
}

// Empty reports no data.
func (e *Extension) Empty() bool {
	return e == nil || len(e.Cities)+len(e.Players)+len(e.Scripts) == 0
}

func cityKeyOf(owner, city int32) string { return fmt.Sprintf("%d/%d", owner, city) }

// CaptureExtension collects s's custom-slot data; nil when there is none.
func CaptureExtension(s *assets.Savegame) *Extension {
	if s == nil {
		return nil
	}
	e := &Extension{Cities: map[string]CityExtension{}, Players: map[string]PlayerExtension{}}
	for i := range s.Players {
		p := &s.Players[i]
		for _, c := range p.Cities {
			if c == nil || len(c.CustomSlots)+len(c.CustomTraining)+len(c.Earnings) == 0 {
				continue
			}
			ce := CityExtension{}
			for slot, l := range c.CustomSlots {
				if len(l) == 0 {
					continue
				}
				if ce.Slots == nil {
					ce.Slots = map[string][]uint32{}
				}
				ce.Slots[strconv.Itoa(slot)] = append([]uint32(nil), l...)
			}
			for slot, n := range c.CustomTraining {
				if n == 0 {
					continue
				}
				if ce.Training == nil {
					ce.Training = map[string]int32{}
				}
				ce.Training[strconv.Itoa(slot)] = n
			}
			for _, en := range c.Earnings {
				ce.Earnings = append(ce.Earnings, [2]int64{int64(en.Tick), int64(en.Gold)})
			}
			if len(ce.Slots)+len(ce.Training)+len(ce.Earnings) != 0 {
				e.Cities[cityKeyOf(p.ID, c.ID)] = ce
			}
		}
		if len(p.CustomResearch) != 0 {
			pe := PlayerExtension{Research: map[string]ResearchExtension{}}
			for id, r := range p.CustomResearch {
				if r != nil && *r != (assets.ResearchEntry{}) {
					pe.Research[strconv.Itoa(int(id))] = ResearchExtension{Flag: r.Flag, Progress: r.Progress}
				}
			}
			if len(pe.Research) != 0 {
				e.Players[strconv.Itoa(int(p.ID))] = pe
			}
		}
	}
	if e.Empty() {
		return nil
	}
	return e
}

// Apply restores the data into s (a save just loaded with its sidecar).
// It refuses data that names a missing player or city or an original slot
// or research id: the save and its sidecar do not belong together.
func (e *Extension) Apply(s *assets.Savegame) error {
	if e.Empty() {
		return nil
	}
	num := func(k string, min int) (int, error) {
		v, err := strconv.Atoi(k)
		if err != nil || v < min {
			return 0, fmt.Errorf("sidecar: %q is not a custom id (>= %d)", k, min)
		}
		return v, nil
	}
	keys := make([]string, 0, len(e.Cities))
	for k := range e.Cities {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		owner, city, ok := strings.Cut(k, "/")
		o, err1 := strconv.Atoi(owner)
		ci, err2 := strconv.Atoi(city)
		if !ok || err1 != nil || err2 != nil {
			return fmt.Errorf("sidecar: city key %q is not owner/city", k)
		}
		p, found := s.PlayerByID(o)
		if !found {
			return fmt.Errorf("sidecar: no player %d", o)
		}
		c, found := p.CityByID(int32(ci))
		if !found {
			return fmt.Errorf("sidecar: player %d has no city %d", o, ci)
		}
		ce := e.Cities[k]
		for sk, l := range ce.Slots {
			slot, err := num(sk, assets.CustomSlotBase)
			if err != nil {
				return err
			}
			c.SetSlot(slot, append([]uint32(nil), l...))
		}
		for sk, n := range ce.Training {
			slot, err := num(sk, assets.CustomSlotBase)
			if err != nil {
				return err
			}
			c.AddTraining(slot, n-c.TrainingAt(slot))
		}
		c.Earnings = nil
		for _, en := range ce.Earnings {
			if en[0] < 0 || en[0] > math.MaxUint32 || en[1] < math.MinInt32 || en[1] > math.MaxInt32 {
				return fmt.Errorf("sidecar: city %s: earning %v out of range", k, en)
			}
			c.Earnings = append(c.Earnings, assets.Earning{Tick: uint32(en[0]), Gold: int32(en[1])})
		}
	}
	for pk, pe := range e.Players {
		id, err := strconv.Atoi(pk)
		if err != nil {
			return fmt.Errorf("sidecar: player key %q", pk)
		}
		p, found := s.PlayerByID(id)
		if !found {
			return fmt.Errorf("sidecar: no player %d", id)
		}
		for rk, r := range pe.Research {
			rid, err := num(rk, assets.CustomResearchBase)
			if err != nil {
				return err
			}
			*p.ResearchRef(int32(rid)) = assets.ResearchEntry{Flag: r.Flag, Progress: r.Progress}
		}
	}
	return nil
}
