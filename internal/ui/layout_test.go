package ui

import (
	"math"
	"testing"
)

func TestOriginalLayout(t *testing.T) {
	if MapWidth != 832 || PanelX != 832 || PanelWidth != 192 {
		t.Fatalf("map/panel split = %d/%d/%d", MapWidth, PanelX, PanelWidth)
	}
	if DetailX != 836 || DetailY != 335 || DetailHeight != 433 {
		t.Fatalf("detail panel = (%d,%d) height %d", DetailX, DetailY, DetailHeight)
	}
}

func TestTransformLogicalPoint(t *testing.T) {
	tr := NewTransform(2048, 1536)
	if !tr.Valid || tr.Scale != 2 || tr.OriginX != 0 || tr.OriginY != 0 {
		t.Fatalf("transform = %+v", tr)
	}
	x, y, ok := tr.LogicalPoint(2047, 1535)
	if !ok || x != 1023 || y != 767 {
		t.Fatalf("bottom-right = (%d,%d,%v)", x, y, ok)
	}
	if _, _, ok := tr.LogicalPoint(2048, 1536); ok {
		t.Fatal("outside point hit the logical client")
	}
}

func TestTransformLetterbox(t *testing.T) {
	tr := NewTransform(2048, 768)
	if tr.Scale != 1 || tr.OriginX != 512 || tr.OriginY != 0 {
		t.Fatalf("letterboxed transform = %+v", tr)
	}
	if _, _, ok := tr.LogicalPoint(511, 360); ok {
		t.Fatal("left letterbox hit the logical client")
	}
	x, y, ok := tr.LogicalPoint(512, 0)
	if !ok || x != 0 || y != 0 {
		t.Fatalf("logical origin = (%d,%d,%v)", x, y, ok)
	}
}

func TestTransformRejectsEmptyHost(t *testing.T) {
	if tr := NewTransform(0, 768); tr.Valid {
		t.Fatalf("zero-width transform is valid: %+v", tr)
	}
}

func TestInterface800Layout(t *testing.T) {
	l, err := LayoutForWidth(800)
	if err != nil {
		t.Fatal(err)
	}
	if l.MapWidth() != 608 || l.Height() != 600 || l.PanelInputX(614) != MinimapX {
		t.Fatalf("unexpected compact geometry: %+v", l)
	}
	tr := l.Transform(1000, 600)
	if x, y, ok := tr.LogicalPoint(708, 6); !ok || x != 608 || y != 6 {
		t.Fatalf("panel edge = (%d,%d,%v)", x, y, ok)
	}
	if _, _, ok := tr.LogicalPoint(900, 6); ok {
		t.Fatal("right letterbox hit the interface")
	}
	if _, err := LayoutForWidth(900); err == nil {
		t.Fatal("accepted an unsupported interface width")
	}
	build := make([]BuildItem, 15)
	x := l.PanelInputX(622)
	if g := l.BuildGrid(); g.Per != 8 {
		t.Fatalf("compact build grid shows %d, want 8", g.Per)
	}
	if got := l.BuildAt(build, 1, x, BuildOriginY); got != 2 {
		t.Fatalf("compact build row 1 starts at %d, want 2", got)
	}
	if got := l.BuildAt(build, 0, x, BuildOriginY+4*BuildStrideY); got != -1 {
		t.Fatalf("clipped build row is clickable: item %d", got)
	}
	train := make([]TrainingEntry, 8)
	if got := l.TrainingItemAt(train, 1, x, DetailY+TrainingOriginY); got != 2 {
		t.Fatalf("compact training row 1 starts at %d, want 2", got)
	}
	for _, building := range []int32{0, 1} {
		r := Residents{Building: building, Entries: make([]ResidentEntry, 16)}
		for i := range r.Entries {
			r.Entries[i].Count = 1
		}
		if got := l.ResidentsItemAt(r, 1, x, DetailY+r.originY()); got != 3 {
			t.Fatalf("building %d: compact resident row 1 starts at %d, want 3", building, got)
		}
	}
}

func TestWideLayoutRects(t *testing.T) {
	for _, tc := range []struct {
		hostW, hostH, percent int
		w, h                  int
		scale                 float64
		ok                    bool
	}{
		// Fit: the panel fills the height, wide screens get more map.
		{1024, 768, 0, 1024, 768, 1, true},
		{1920, 1080, 0, 1365, 768, 1.40625, true},
		{2560, 1440, 0, 1365, 768, 1.875, true},
		{3840, 2160, 0, 1365, 768, 2.8125, true},
		// Narrower than 4:3: the 1024-wide client fits the width.
		{1600, 1600, 0, 1024, 1024, 1.5625, true},
		// Fixed scales show more map; one above the fit is lowered.
		{2560, 1440, 100, 2560, 1440, 1, true},
		{2560, 1440, 125, 2048, 1152, 1.25, true},
		{2560, 1440, 300, 1365, 768, 1.875, true},
		{1000, 768, 0, 0, 0, 0, false},
	} {
		got, ok := WideLayout(tc.hostW, tc.hostH, tc.percent)
		if ok != tc.ok {
			t.Errorf("WideLayout(%d, %d, %d): ok %v", tc.hostW, tc.hostH, tc.percent, ok)
			continue
		}
		if ok && (got.Width() != tc.w || got.Height() != tc.h || got.Scale() != tc.scale) {
			t.Errorf("WideLayout(%d, %d, %d) = %dx%d at %v; want %dx%d at %v",
				tc.hostW, tc.hostH, tc.percent, got.Width(), got.Height(), got.Scale(), tc.w, tc.h, tc.scale)
		}
		if ok && (float64(got.Width())*got.Scale() > float64(tc.hostW)+1e-9 || float64(got.Height())*got.Scale() > float64(tc.hostH)+1e-9) {
			t.Errorf("WideLayout(%d, %d, %d): client overflows the window", tc.hostW, tc.hostH, tc.percent)
		}
	}
	l, _ := WideLayout(2560, 1440, 0)
	if l.MapWidth() != 1365-PanelWidth || l.PanelHeight() != LogicalHeight {
		t.Errorf("map %d, panel height %d", l.MapWidth(), l.PanelHeight())
	}
	if !l.OffsetPanel() || !l.Wide() {
		t.Errorf("OffsetPanel %v Wide %v", l.OffsetPanel(), l.Wide())
	}
	// The panel's widgets keep their 1024-based coordinates.
	if x := l.PanelInputX(l.MapWidth()); x != PanelX {
		t.Errorf("PanelInputX(map edge) = %d, want %d", x, PanelX)
	}
	if rows := l.panelRows(0, 10); rows != (Layout{}).panelRows(0, 10) {
		t.Errorf("panel rows %d differ from INTERFACE1024's", rows)
	}
}

func TestWideLayoutInputRoundTrip(t *testing.T) {
	for _, host := range [][2]int{{1920, 1080}, {2560, 1440}, {3840, 2160}, {2048 + 37, 1536 + 11}} {
		l, ok := WideLayout(host[0], host[1], 0)
		if !ok {
			t.Fatalf("%v: no wide layout", host)
		}
		tr := l.Transform(host[0], host[1])
		if tr.Scale != l.Scale() {
			t.Fatalf("%v: transform scale %v, layout %v", host, tr.Scale, l.Scale())
		}
		s := tr.Scale
		for _, p := range [][2]int{{0, 0}, {l.MapWidth() - 1, 5}, {l.MapWidth(), 300}, {l.Width() - 1, l.Height() - 1}} {
			// The first host pixel inside the logical pixel (s ≥ 1).
			hx := int(math.Ceil(tr.OriginX + float64(p[0])*s))
			hy := int(math.Ceil(tr.OriginY + float64(p[1])*s))
			x, y, in := tr.LogicalPoint(hx, hy)
			if !in || x != p[0] || y != p[1] {
				t.Errorf("%v: host (%d,%d) -> (%d,%d,%v), want %v", host, hx, hy, x, y, in, p)
			}
		}
	}
}

func TestDefaultLayoutUnchanged(t *testing.T) {
	var l Layout
	if l.Wide() || l.OffsetPanel() || l.Scale() != 1 || l.PanelHeight() != l.Height() {
		t.Errorf("zero layout: wide %v offset %v scale %v panel %d", l.Wide(), l.OffsetPanel(), l.Scale(), l.PanelHeight())
	}
	c, _ := LayoutForWidth(800)
	if c.PanelHeight() != c.Height() || !c.OffsetPanel() {
		t.Errorf("800 layout: panel %d height %d", c.PanelHeight(), c.Height())
	}
}
