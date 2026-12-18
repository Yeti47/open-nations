package ui

import "time"

// caretClock is the text field draw's blink clock: one clock for every
// focused field, started at the first draw (flag bit 0) and restarted
// at the first draw more than 400 ms later.
type caretClock struct {
	start time.Time
	now   func() time.Time
}

// caret is the character appended to the field's text: " " while at most
// 200 ms (< 0xC9) have passed since the clock started, then "_".
func (c *caretClock) caret() string {
	now := time.Now()
	if c.now != nil {
		now = c.now()
	}
	if c.start.IsZero() {
		c.start = now
	}
	el := now.Sub(c.start)
	ch := "_"
	if el < 201*time.Millisecond {
		ch = " "
	}
	if el > 400*time.Millisecond {
		c.start = now
	}
	return ch
}
