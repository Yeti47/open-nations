package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Work layers: the finished building's dv.od layers with flag 0x20
// (display list +0x1C4, PE0 and the Weapon factory's RA0). Four display
// events drive them: 0x2D starts them, 0x40 stops them, 0x2E activates
// the display (+0x1FD = 1 and, unless the building trains or produces,
// starts them) and 0x2F deactivates it (+0x1FD = 0, stop). Started layers
// play from frame 0 with their record's rate and mode; a stopped layer
// holds the frame it reached. The clocks are display state and not saved.

// workClock is the shared start/stop time of a building's work layers
// (each layer instance has its own +0x0C/+0x20, but every event starts or
// stops the whole list at once).
type workClock struct {
	start, stop float64
	running     bool
}

// startWork is event 0x2D's execute the original.
func (w *World) startWork(b uint16) {
	w.work[b] = workClock{start: w.Clock(), running: true}
}

// stopWork is event 0x40's execute the original: the original makes the
// current frame the base of every layer and stops it; a layer that is not
// running keeps its base.
func (w *World) stopWork(b uint16) {
	if c, ok := w.work[b]; ok && c.running {
		c.running, c.stop = false, w.Clock()
		w.work[b] = c
	}
}

// worksAlways: a building that neither trains (.odb +0xC0 != 5) nor
// produces (.odb +0x11C == -1) runs its work layers for as long as it is
// active.
func (w *World) worksAlways(b *assets.Entity) bool {
	o, ok := w.object(b.Layer, b.Slot)
	return ok && o.Class != classTraining && o.ProductionID == -1
}

// activateDisplay is event 0x2E (on every activation), by id: sets
// +0x1FD, reveals fog for local/allied/trading buildings, and starts
// always-on work layers.
func (w *World) activateDisplay(id uint16) {
	b := w.entity(id)
	if b == nil {
		return
	}
	if !b.DisplayActive {
		b.DisplayActive = true
		w.buildingFog(b, true)
	}
	if w.worksAlways(b) {
		w.startWork(id)
	}
}

// deactivateDisplay is event 0x2F: clears +0x1FD, hides fog for revealed
// buildings, and stops work layers.
func (w *World) deactivateDisplay(b *assets.Entity) {
	if b != nil && b.DisplayActive {
		b.DisplayActive = false
		w.buildingFog(b, false)
	}
	w.stopWork(b.ID)
}

// restoreWork: +0x1FD set (a finished building, BuildingState 2 in every
// save) and worksAlways start the work layers; every other building loads
// with them on frame 0.
func (w *World) restoreWork() {
	for i := range w.save.Entities {
		b := &w.save.Entities[i]
		if b.Kind == 1 && b.BuildingState == assets.BuildingFinished && w.worksAlways(b) {
			w.startWork(b.ID)
		}
	}
}

// WorkFrame is the frame clock for one of building b's work layers of the
// given frame count, rate and mode (the dv.od layer record's +0x18 and
// +0x1C): frame 0 until the first start, then the clock from that start,
// held at the stop time once stopped.
func (w *World) WorkFrame(b uint16, frames, fps, mode int) int {
	c, ok := w.work[b]
	if !ok {
		return 0
	}
	end := w.Clock()
	if !c.running {
		end = c.stop
	}
	return LayerFrame(0, int((end-c.start)*1000), frames, fps, mode)
}
