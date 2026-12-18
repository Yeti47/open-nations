package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestODBUIFields(t *testing.T) {
	o, err := LoadODB(filepath.Join(dataDir(t), "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	for _, obj := range o.order {
		if obj.Name == "" {
			t.Errorf("(%d,%d): empty object name", obj.Layer, obj.Slot)
		}
	}
	town, ok := o.At(0, 40)
	if !ok {
		t.Fatal("Town hall not found")
	}
	if town.Name != "Town hall" || town.Kind != 1 || town.ProducerSlot != 36 ||
		town.ResearchID != -1 || town.Group != 0 || town.Production != 25 {
		t.Fatalf("Town hall UI fields = %+v", town)
	}
	dwellings, ok := o.At(0, 37)
	if !ok {
		t.Fatal("Dwellings not found")
	}
	wantCosts := [9]uint32{0, 5, 2}
	if dwellings.Name != "Dwellings" || dwellings.Costs != wantCosts || dwellings.ProducerSlot != 40 {
		t.Fatalf("Dwellings UI fields = %+v", dwellings)
	}
	school, _ := o.At(0, 55)
	if school.Class != 5 || school.ResearchID != -1 {
		t.Fatalf("School class/research = %d/%d", school.Class, school.ResearchID)
	}
}

// TestODBStepCosts pins the +0xC4..+0xD0 row the original uses for step delay.
func TestODBStepCosts(t *testing.T) {
	o, err := LoadODB(testdata.EN("Data", "dv.odb"))
	if err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	for _, obj := range o.Objects() {
		if obj.Kind == 0 && obj.StepCost != [4]int{5, 6, 7, 8} {
			t.Fatalf("(%d,%d) step cost = %v, want [5 6 7 8]", obj.Layer, obj.Slot, obj.StepCost)
		}
	}
}
