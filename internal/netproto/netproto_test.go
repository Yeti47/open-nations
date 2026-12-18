package netproto

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/sim"
)

func TestTextRules(t *testing.T) {
	typed := "J\xfcrgen \xe9t\xe9" // Windows-1252 bytes as cmd/game types them
	wire := Latin1ToUTF8(typed)
	if wire != "Jürgen été" || !ValidText(wire, MaxName) {
		t.Fatalf("wire %q", wire)
	}
	if back := UTF8ToLatin1(wire); back != typed {
		t.Fatalf("back %q", back)
	}
	if UTF8ToLatin1("a€b") != "a?b" {
		t.Fatal("non-Latin-1 rune")
	}
	for _, bad := range []string{"", "a\nb", "\xff", string(make([]rune, MaxName+1))} {
		if ValidText(bad, MaxName) {
			t.Errorf("ValidText(%q) accepted", bad)
		}
	}
	if !ValidText("ääääääääääääääääääääääääääääääää", MaxName) { // 32 characters, 64 bytes
		t.Error("32 two-byte characters refused")
	}
}

func TestFramesRoundTrip(t *testing.T) {
	cmds := []sim.Command{
		{Op: sim.CmdMove, Player: 2, IDs: []uint16{1, 65535}, Args: []int32{-5, 1 << 30}},
		{Op: sim.CmdRename, Player: 0, IDs: []uint16{7}, Text: []byte("Neu\xfc")},
		{Op: sim.CmdSpeed, Args: []int32{50}},
	}
	b, err := EncodeBatch(77, cmds)
	if err != nil {
		t.Fatal(err)
	}
	turn, got, err := DecodeBatch(b)
	if err != nil || turn != 77 || len(got) != 3 || got[0].IDs[1] != 65535 || got[0].Args[1] != 1<<30 || string(got[1].Text) != "Neu\xfc" {
		t.Fatalf("batch %d %+v %v", turn, got, err)
	}
	b, err = EncodeTurn(78, cmds)
	if err != nil {
		t.Fatal(err)
	}
	turn, got, err = DecodeTurn(b)
	if err != nil || turn != 78 || len(got) != 3 || got[0].Player != 2 || got[2].Op != sim.CmdSpeed {
		t.Fatalf("turn %d %+v %v", turn, got, err)
	}
	for _, bad := range [][]byte{nil, {FrameTurn}, {FrameBatch, 1, 0, 0, 0, 0x14}, append([]byte{FrameTurn, 0, 0, 0, 0, 9, 0}, 1)} {
		if _, _, err := DecodeTurn(bad); err == nil {
			if _, _, err := DecodeBatch(bad); err == nil {
				t.Errorf("malformed frame %x accepted", bad)
			}
		}
	}
	m, err := DecodeMsg(Msg{T: TChat, To: -1, Text: "hi"}.Encode())
	if err != nil || m.T != TChat || m.To != -1 || m.Text != "hi" {
		t.Fatalf("msg %+v %v", m, err)
	}
	if _, err := DecodeMsg([]byte(`{"x":1}`)); err == nil {
		t.Error("message without type accepted")
	}
}
