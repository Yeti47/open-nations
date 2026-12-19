package main

import (
	"errors"
	"testing"

	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestNetPaste: the server and secret edit boxes have a Paste button,
// Ctrl+V pastes in any edit box, and a paste takes the clipboard's first
// line as typed text (field limit, single-byte characters).
func TestNetPaste(t *testing.T) {
	clip, clipErr := "  wss://lobby.example.org/ws \nsecond line", error(nil)
	defer func(old func() (string, error)) { readClipboard = old }(readClipboard)
	readClipboard = func() (string, error) { return clip, clipErr }

	a := netTestApp(t, "http://127.0.0.1:1", "Eve")
	hasPaste := func() bool {
		_, ok := ui.BuildMenuLayout(nil, a.menu).Button(ui.BtnNetPaste)
		return ok
	}
	a.triggerMenuButton(ui.BtnNetServer)
	if !hasPaste() {
		t.Fatal("the server field has no Paste button")
	}
	a.menu.Net.EditText = ""
	a.triggerMenuButton(ui.BtnNetPaste)
	if got := a.menu.Net.EditText; got != "wss://lobby.example.org/ws" {
		t.Fatalf("pasted %q", got)
	}
	a.triggerMenuButton(ui.BtnOK)
	if a.cfg.port.Server != "wss://lobby.example.org/ws" {
		t.Fatalf("server %q", a.cfg.port.Server)
	}

	// The secret: Paste beside Show / Hide, Ctrl+V appends.
	a.triggerMenuButton(ui.BtnNetSecret)
	l := ui.BuildMenuLayout(nil, a.menu)
	show, ok1 := l.Button(ui.BtnNetShowSecret)
	paste, ok2 := l.Button(ui.BtnNetPaste)
	if !ok1 || !ok2 || show.Rect.Overlaps(paste.Rect) {
		t.Fatalf("secret buttons %v %v overlap or missing", show.Rect, paste.Rect)
	}
	clip = "s3crét€" // é is Windows-1252 0xE9; € is not a single byte here
	a.menu.Net.EditText = "x"
	a.netTyping(a.menu, nil, false, false, true)
	if got := a.menu.Net.EditText; got != "xs3cr\xe9t" {
		t.Fatalf("pasted secret %q", got)
	}

	// A failed read leaves the text and says so.
	clipErr = errors.New("no reader")
	a.netTyping(a.menu, nil, false, false, true)
	if a.menu.Net.EditText != "xs3cr\xe9t" || a.menu.Notice != i18n.Text(a.ui.TextLang(), i18n.NetPasteFailed) {
		t.Fatalf("after a failed paste: %q notice %q", a.menu.Net.EditText, a.menu.Notice)
	}
	clipErr = nil
	a.triggerMenuButton(ui.BtnBack)

	// The name has no Paste button, but Ctrl+V still works.
	a.triggerMenuButton(ui.BtnNetName)
	if hasPaste() {
		t.Fatal("the name field has a Paste button")
	}
	clip = "Mallory"
	a.menu.Net.EditText = ""
	a.netTyping(a.menu, nil, false, false, true)
	if a.menu.Net.EditText != "Mallory" {
		t.Fatalf("pasted name %q", a.menu.Net.EditText)
	}
}
