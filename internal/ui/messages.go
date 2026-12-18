package ui

import "github.com/Yeti47/open-nations/internal/assets"

// Player messages: MessageLog is the local player's message sink +0x22C
// together with the message manager's on-screen list (with speech off,
// the Space jump at). Times are milliseconds of a caller-supplied clock
// (the original's GetTickCount).

// MessageSlots is the sink's size: one {throttle, last} pair per
// Mentor.tdb record (0x290 bytes).
const MessageSlots = 82

// messageLife is the original's display time.
const messageLife = 5000

// MessageX and MessageY0/MessageStep place the list: x = 20, y = 12
// + 20·k.
const (
	MessageX     = 20
	MessageY0    = 12
	MessageStep  = 20
	noMessageCel = -1
)

// MessageEntry is one node: +0x08 expiry, +0x0C text, +0x10/+0x14
// cell (-1 none).
type MessageEntry struct {
	Expiry int64
	Text   string
	X, Y   int32
}

type messageSlot struct {
	throttle int64
	last     int64
	posted   bool
}

// MessageLog holds the sink and the list. A nil log ignores posts.
type MessageLog struct {
	text    *assets.TextTable
	sink    [MessageSlots]messageSlot
	entries []MessageEntry
}

// NewMessageLog uses Mentor.tdb for the texts; a nil table shows empty
// lines.
func NewMessageLog(text *assets.TextTable) *MessageLog {
	return &MessageLog{text: text}
}

// Post posts a message, followed by event 0x4D's handler with speech
// off: the throttle is stored; with a throttle, a repeat within it is
// dropped, else the time is kept. A shown message is appended with expiry
// now + 5000. It reports whether the line was added.
// [deviation] A never-posted id is not throttled (the original compares
// with last = 0); ids beyond the sink have no slot and are never throttled
// (the original writes past the block).
func (l *MessageLog) Post(now int64, id, throttle int, x, y int32) bool {
	if l == nil {
		return false
	}
	if id >= 0 && id < MessageSlots {
		s := &l.sink[id]
		s.throttle = int64(throttle)
		if throttle != 0 {
			if s.posted && absMs(s.last-now) < s.throttle {
				return false
			}
			s.last, s.posted = now, true
		}
	}
	l.entries = append(l.entries, MessageEntry{Expiry: now + messageLife, Text: l.textOf(id), X: x, Y: y})
	return true
}

// PostScript appends a sim script's message: no sink slot, so no
// throttle; shown for the usual 5 s, with its cell for the Space jump
// (-1 none). [enhancement] sim_scripts
func (l *MessageLog) PostScript(now int64, text string, x, y int32) {
	if l == nil {
		return
	}
	l.entries = append(l.entries, MessageEntry{Expiry: now + messageLife, Text: text, X: x, Y: y})
}

// Mark: id counts as shown now and stays silent for throttle ms.
func (l *MessageLog) Mark(now int64, id, throttle int) {
	if l == nil {
		return
	}
	if id < 0 || id >= MessageSlots {
		return
	}
	l.sink[id] = messageSlot{throttle: int64(throttle), last: now, posted: true}
}

// NeverExpires is the expiry of the original's pause line: now + (-1001 -
// now) is 0xFFFFFC17 in the unsigned compare, so it stays until the
// original removes it.
const NeverExpires = int64(0xFFFFFC17)

// PostText appends a line outside the sink (the F12 and pause lines
// with a DV.tdb text) with the given expiry.
func (l *MessageLog) PostText(text string, expiry int64) {
	if l == nil {
		return
	}
	l.entries = append(l.entries, MessageEntry{Expiry: expiry, Text: text, X: noMessageCel, Y: noMessageCel})
}

// RemoveText drops every line with exactly this text (string-compare
// loop over the list).
func (l *MessageLog) RemoveText(text string) {
	if l == nil {
		return
	}
	kept := l.entries[:0]
	for _, e := range l.entries {
		if e.Text != text {
			kept = append(kept, e)
		}
	}
	l.entries = kept
}

// Expire: entries with expiry < now go.
func (l *MessageLog) Expire(now int64) {
	if l == nil {
		return
	}
	kept := l.entries[:0]
	for _, e := range l.entries {
		if e.Expiry >= now {
			kept = append(kept, e)
		}
	}
	l.entries = kept
}

// Lines returns the shown texts in list order (drawn at y = 12 + 20·k).
func (l *MessageLog) Lines() []string {
	if l == nil {
		return nil
	}
	out := make([]string, len(l.entries))
	for i, e := range l.entries {
		out[i] = e.Text
	}
	return out
}

// Jump is the Space key: the first entry with a cell gives the camera
// cell and loses its position.
func (l *MessageLog) Jump() (x, y int32, ok bool) {
	if l == nil {
		return 0, 0, false
	}
	for i := range l.entries {
		e := &l.entries[i]
		if e.X == noMessageCel {
			continue
		}
		x, y = e.X, e.Y
		e.X, e.Y = noMessageCel, noMessageCel
		return x, y, true
	}
	return 0, 0, false
}

func (l *MessageLog) textOf(id int) string {
	if l.text == nil || id < 0 {
		return ""
	}
	s, _ := l.text.Text(uint32(id))
	return s
}

func absMs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
