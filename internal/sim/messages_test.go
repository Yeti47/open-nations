package sim

import "testing"

// captureMessages records every OnMessage post.
func captureMessages(w *World) *[]Message {
	var got []Message
	w.OnMessage = func(m Message) { got = append(got, m) }
	return &got
}

// TestDefeatMessage045: AI player 0 losing its last city on SAVEGAME.045
// posts 0x17 + 0 (no cell) to the human player only; the AI's own 0x15
// has no sink (+0x22C is 0 for AI players).
func TestDefeatMessage045(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.045")
	got := captureMessages(w)
	destroyAndSettle(t, w, 1320)
	defeat := 0
	for _, m := range *got {
		p, _ := w.save.PlayerByID(int(m.Player))
		if p == nil || p.AI {
			t.Errorf("message %#x posted to AI player %d", m.ID, m.Player)
		}
		if m.ID == MsgCityDestroyed {
			t.Errorf("0x15 posted to player %d (the city's owner is AI)", m.Player)
		}
		if m.ID == MsgDefeated {
			defeat++
			if m.X != -1 || m.Y != -1 || !m.Flag || m.Throttle != 0 {
				t.Errorf("0x17: %+v, want no cell, flag 1, no throttle", m)
			}
		}
	}
	if defeat != 1 {
		t.Errorf("%d defeat messages, want 1 (the human player): %+v", defeat, *got)
	}
}

// TestLowGoldMessage: the original post 0x12 (flag 1, 2m, no cell)
// whenever the clamped gold is below 6, for a player with a sink.
func TestLowGoldMessage(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.045")
	got := captureMessages(w)
	var human, ai = -1, -1
	for i := range w.save.Players {
		if w.save.Players[i].AI {
			ai = i
		} else {
			human = i
		}
	}
	if human < 0 || ai < 0 {
		t.Fatal("045 needs a human and an AI player")
	}
	h, a := &w.save.Players[human], &w.save.Players[ai]
	h.Gold, a.Gold = 10, 10
	w.addGold(h, -4) // 6: not below 6
	w.addGold(a, -9) // AI: no sink
	if len(*got) != 0 {
		t.Fatalf("posts %+v, want none", *got)
	}
	w.addGold(h, -20) // clamps to 0
	if len(*got) != 1 || h.Gold != 0 {
		t.Fatalf("gold %d posts %+v, want 0 and one 0x12", h.Gold, *got)
	}
	if m := (*got)[0]; m.ID != MsgLowGold || !m.Flag || m.Throttle != msgThrottle || m.X != -1 {
		t.Errorf("post %+v, want 0x12 flag 1 throttle 2m no cell", m)
	}
	w.addGold(h, 3) // still below 6: an income gain posts too
	if len(*got) != 2 {
		t.Errorf("%d posts after a gain to 3, want 2", len(*got))
	}
}
