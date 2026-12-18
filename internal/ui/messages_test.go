package ui

import (
	"os"
	"reflect"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestMessageLogThrottle(t *testing.T) {
	l := NewMessageLog(nil)
	if !l.Post(1000, 0x12, 120000, -1, -1) {
		t.Fatal("first post dropped")
	}
	if l.Post(60000, 0x12, 120000, -1, -1) {
		t.Error("repeat within the throttle shown")
	}
	if !l.Post(121000, 0x12, 120000, -1, -1) {
		t.Error("repeat after the throttle dropped")
	}
	// Throttle 0 never suppresses and keeps no time.
	for i := 0; i < 3; i++ {
		if !l.Post(121000, 0x01, 0, 5, 6) {
			t.Error("unthrottled post dropped")
		}
	}
	// A mark silences without posting.
	l.Mark(130000, 0x2A, 120000)
	if l.Post(200000, 0x2A, 120000, 1, 1) {
		t.Error("marked id shown within its throttle")
	}
	// Ids beyond the sink are shown, unthrottled.
	if !l.Post(200000, 0x52, 120000, -1, -1) || !l.Post(200000, 0x52, 120000, -1, -1) {
		t.Error("id 0x52 throttled")
	}
}

func TestMessageLogExpiryAndJump(t *testing.T) {
	l := NewMessageLog(nil)
	l.Post(0, 0x01, 0, -1, -1)
	l.Post(100, 0x0A, 0, 10, 20)
	l.Post(200, 0x0B, 0, 30, 40)
	if x, y, ok := l.Jump(); !ok || x != 10 || y != 20 {
		t.Fatalf("jump %d,%d %v, want 10,20", x, y, ok)
	}
	if x, y, ok := l.Jump(); !ok || x != 30 || y != 40 {
		t.Fatalf("second jump %d,%d %v, want 30,40", x, y, ok)
	}
	if _, _, ok := l.Jump(); ok {
		t.Error("third jump found a cell")
	}
	l.Expire(5000) // expiry 5000 is not < 5000
	if n := len(l.Lines()); n != 3 {
		t.Errorf("%d lines at 5000, want 3", n)
	}
	l.Expire(5101)
	if n := len(l.Lines()); n != 1 {
		t.Errorf("%d lines at 5101, want 1", n)
	}
}

func TestMessageLogMentorTexts(t *testing.T) {
	path := testdata.EN("Data", "Mentor.tdb")
	if _, err := os.Stat(path); err != nil {
		t.Skip("no game data")
	}
	tdb, err := assets.LoadTextTable(path)
	if err != nil {
		t.Fatal(err)
	}
	l := NewMessageLog(tdb)
	l.Post(0, 0x02, 0, -1, -1)
	l.Post(0, 0x00, 0, -1, -1) // resource 4's .odb +0x130: the empty line
	l.Post(0, 0x55, 0, -1, -1) // beyond the 82 records: empty
	want := []string{"You need wood!", "", ""}
	if got := l.Lines(); !reflect.DeepEqual(got, want) {
		t.Errorf("lines %q, want %q", got, want)
	}
}
