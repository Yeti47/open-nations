package enhance

import "testing"

func TestEnhancementsDefaultOff(t *testing.T) {
	var s Set
	for _, e := range All {
		if s.Enabled(e.ID) {
			t.Errorf("%s enabled in the zero Set", e.ID)
		}
	}
	for _, ui := range []float64{1, 1.40625, 1.875, 2, 2.8125} {
		if k := s.TextureScale(ui); k != 1 {
			t.Errorf("zero Set: TextureScale(%v) = %d, want 1", ui, k)
		}
	}
	if d := s.SimDigest(); d != "" {
		t.Errorf("zero Set: SimDigest = %q, want empty", d)
	}
	// Both tier-1 enhancements are presentation only: the hello digest
	// must not change when they are on.
	on := Set{WideView: true, Upscale: true, Scale: 200, Fullscreen: true, DragPan: true, VolumeCut: 50}
	if d := on.SimDigest(); d != "" {
		t.Errorf("tier-1 set: SimDigest = %q, want empty", d)
	}
}

// TestMasterVolume: the zero Set keeps the original's levels, and the
// volume round-trips through the stored cut.
func TestMasterVolume(t *testing.T) {
	var s Set
	if s.MasterVolume() != 100 || s.MasterLevel() != 1 {
		t.Fatalf("zero Set: master %d level %v", s.MasterVolume(), s.MasterLevel())
	}
	for _, v := range []int{0, 1, 55, 100} {
		if got := s.WithMasterVolume(v).MasterVolume(); got != v {
			t.Errorf("WithMasterVolume(%d) = %d", v, got)
		}
	}
	if got := s.WithMasterVolume(-5).MasterVolume(); got != 0 {
		t.Errorf("below 0: %d", got)
	}
	if got := (Set{VolumeCut: 250}).Valid().VolumeCut; got != 100 {
		t.Errorf("Valid kept cut %d", got)
	}
	if !s.WithMasterVolume(50).Enabled(MasterVolume) || s.WithMasterVolume(100).Enabled(MasterVolume) {
		t.Error("Enabled(master_volume)")
	}
}

func TestParseEnhance(t *testing.T) {
	for _, tc := range []struct {
		flag string
		base Set
		want Set
		bad  bool
	}{
		{flag: "", want: Set{}},
		{flag: "wide", want: Set{WideView: true}},
		{flag: "wide,upscale,scale=150", want: Set{WideView: true, Upscale: true, Scale: 150}},
		{flag: " wide_view , scale=0", want: Set{WideView: true}},
		{flag: "scale=fit", base: Set{Scale: 200}, want: Set{}},
		{flag: "scale=auto", base: Set{Scale: 150}, want: Set{}},
		{flag: "scale=125%,fullscreen", want: Set{Scale: 125, Fullscreen: true}},
		{flag: "drag", want: Set{DragPan: true}},
		{flag: "drag_pan,wide", want: Set{DragPan: true, WideView: true}},
		{flag: "off", base: Set{WideView: true, Scale: 300}, want: Set{}},
		{flag: "off,upscale", base: Set{WideView: true}, want: Set{Upscale: true}},
		{flag: "upscale=scale2x", want: Set{Upscale: true, Scaler: ScalerEPX}},
		{flag: "upscale=xbr", want: Set{Upscale: true, Scaler: ScalerXBR}},
		{flag: "upscale=hqx", bad: true},
		{flag: "scale=2", bad: true},
		{flag: "scale=500", bad: true},
		{flag: "scale=x", bad: true},
		{flag: "hd", bad: true},
		{flag: "volume=60", want: Set{VolumeCut: 40}},
		{flag: "volume=100%", base: Set{VolumeCut: 30}, want: Set{}},
		{flag: "volume=0", want: Set{VolumeCut: 100}},
		{flag: "volume=101", bad: true},
	} {
		got, err := Parse(tc.flag, tc.base)
		if (err != nil) != tc.bad {
			t.Errorf("Parse(%q): err = %v, want error %v", tc.flag, err, tc.bad)
			continue
		}
		if !tc.bad && got != tc.want {
			t.Errorf("Parse(%q) = %+v, want %+v", tc.flag, got, tc.want)
		}
	}
}

func TestNextUpscaleCycle(t *testing.T) {
	var s Set
	var got []string
	for range 4 {
		s = s.NextUpscale()
		if s.Upscale {
			got = append(got, s.ActiveScaler().ID)
		} else {
			got = append(got, "off")
		}
	}
	want := []string{"xbr", "scale2x", "off", "xbr"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("cycle %v, want %v", got, want)
		}
	}
	// An upscale set from an older port.json (no scaler) uses the default.
	if (Set{Upscale: true}).ActiveScaler().ID != DefaultScaler {
		t.Error("no scaler does not mean the default")
	}
	if (Set{Scaler: "gone"}).Valid().Scaler != "" {
		t.Error("Valid keeps an unknown scaler")
	}
}

func TestTextureScale(t *testing.T) {
	s := Set{WideView: true, Upscale: true}
	// 1080p, 1440p and 4K fit scales all upscale; 1:1 does not.
	for ui, want := range map[float64]int{1: 1, 1.40625: 2, 1.875: 2, 2.8125: 2} {
		if k := s.TextureScale(ui); k != want {
			t.Errorf("TextureScale(%v) = %d, want %d", ui, k, want)
		}
	}
	if k := (Set{Upscale: true}).TextureScale(2); k != 1 {
		t.Errorf("upscale without the wide view: %d, want 1", k)
	}
	if (Set{Scale: 7}).Valid().Scale != 0 || (Set{Scale: -1}).Valid().Scale != 0 || (Set{Scale: 150}).Valid().Scale != 150 {
		t.Error("Valid mishandles the scale")
	}
	// The menu cycles auto and the fixed scales below the window's fit:
	// a larger one would only be lowered to auto.
	for fit, want := range map[float64][]int{
		1.875:  {0, 100, 125, 150, 175, 0},           // 1440p
		1.4062: {0, 100, 125, 0},                     // 1080p
		2.8125: {0, 100, 125, 150, 175, 200, 250, 0}, // 4K
		4:      {0, 100, 125, 150, 175, 200, 250, 300, 0},
		1:      {0, 0}, // 1024x768: 100 % is auto
	} {
		var cycle []int
		for c := (Set{}); len(cycle) < len(want); c.Scale = c.NextScale(fit) {
			cycle = append(cycle, c.Scale)
		}
		for i := range want {
			if cycle[i] != want[i] {
				t.Fatalf("fit %v: scale cycle %v, want %v", fit, cycle, want)
			}
		}
	}
}
