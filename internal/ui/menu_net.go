package ui

import (
	"fmt"
	"image"
	"strings"

	"github.com/Yeti47/open-nations/internal/i18n"
)

// NetMenu is the state of the port's multiplayer screens. They replace
// the original's DirectPlay screens (A.4: connection, session list, new
// session, nation picker with its chat panel) and reuse their DV.tdb
// strings; the geometry is the port's, on the MAINMENU parchment.
type NetMenu struct {
	// Connect screen: the relay server, whether a secret is stored, and
	// the player name (DV.tdb 91).
	Server    string
	SecretSet bool
	Name      string

	// EditField is the row whose text the INPUT1 box edits (BtnNetServer,
	// BtnNetSecret, BtnNetName, BtnNetSessionName); BtnNone when none.
	// EditText is the text being typed; a secret is drawn masked.
	EditField MenuButtonID
	EditText  string
	// ShowSecret draws the secret in plain text while it is edited (the
	// edit box's Show / Hide toggle; off whenever the box opens).
	ShowSecret bool

	// Busy is a running connection attempt: the screen's buttons are
	// inert until it ends.
	Busy bool

	// Session list (DV.tdb 100): the joinable lobbies.
	Sessions []NetSession

	// New session (DV.tdb 108): name and player count (DV.tdb 109/110);
	// the world parameters are MenuState.InfSize .. InfWealth.
	SessionName string
	Players     int

	// Lobby room.
	Lobby NetLobby
	// Log is the room's text list (DV.tdb 119/120 and chat lines);
	// MenuState.BriefingScroll scrolls it.
	Log []string
	// Chat is the room's chat line (INPUT1 line).
	Chat string

	// Server-side saves (B.11): whether the server keeps saves, the saves
	// list's rows and the save a delete confirmation is about.
	Storage bool
	Saves   []NetSaveRow
	SaveID  string
}

// NetSaveRow is one row of the server's saves list.
type NetSaveRow struct {
	ID   string
	Text string // name, lobby, date and nations, drawn as one row
}

// NetSession is one row of the session list.
type NetSession struct {
	ID      string
	Name    string
	Players int
	Max     int
	// Rejoin marks a started game this player can rejoin (its ticket is
	// stored); RejoinLabel is the row's mark.
	Rejoin      bool
	RejoinLabel string
	// OpenFaction is a resumed game's unclaimed seat this player may take
	// (-1: none), marked with RejoinLabel too (B.11).
	OpenFaction int
}

// NetLobby is a lobby room as the player sees it.
type NetLobby struct {
	Name  string
	Max   int
	Slots []NetSlot
	// Faction is the player's own pick, -1 for none; Ready its flag.
	Faction int
	Ready   bool
	// Host: the player starts the game; CanStart: every seat is ready
	// with its own faction and there are at least two.
	Host     bool
	CanStart bool
	// World parameters (the Never-ending game's values).
	Size, Density, Tech, Wealth int
	// Resume is a resume lobby's save (nil: a new game).
	Resume *NetResume
}

// NetResume is a resume lobby's save (B.11): its name, the saved nations
// and, per nation, whether an empty seat goes to the computer (else it
// waits for a player); SeatLabels are the toggles' texts.
type NetResume struct {
	Save       string
	Factions   []int
	AI         [3]bool
	SeatLabels [3]string
}

// has reports whether faction is one of the save's.
func (r *NetResume) has(faction int) bool {
	for _, f := range r.Factions {
		if f == faction {
			return true
		}
	}
	return false
}

// NetSlot is one seated player.
type NetSlot struct {
	Name    string
	Faction int // -1: none yet
	Ready   bool
	Host    bool
	You     bool
}

// NetFactionName is DV.tdb 116..118, the lobby's nation names.
func NetFactionName(tdb func(uint32, string) string, faction int) string {
	switch faction {
	case 0:
		return tdb(116, "Amazons")
	case 1:
		return tdb(117, "Pimmons")
	case 2:
		return tdb(118, "Sajkhi")
	}
	return "-"
}

// NetEditing reports whether the screen shows its INPUT1 edit box.
func (st *MenuState) NetEditing() bool {
	return st != nil && st.Net.EditField != BtnNone
}

// netEditPrompt is the edit box's prompt for a text row.
func netEditPrompt(tdb func(uint32, string) string, lang string, field MenuButtonID) string {
	switch field {
	case BtnNetServer:
		return i18n.Text(lang, i18n.NetServer)
	case BtnNetSecret:
		return i18n.Text(lang, i18n.NetSecret)
	case BtnNetName:
		return tdb(91, "What is your name?")
	case BtnNetSessionName:
		return tdb(109, "Name of Session")
	case BtnNetSaveName:
		return tdb(73, "Name of game?")
	}
	return ""
}

// fitText shortens s with "..." until it is at most w pixels wide in f.
func fitText(f *FontRenderer, s string, w int) string {
	if f == nil {
		return s
	}
	if sw, _ := f.Measure(s); sw <= w {
		return s
	}
	for len(s) > 0 {
		s = s[:len(s)-1]
		if sw, _ := f.Measure(s + "..."); sw <= w {
			return s + "..."
		}
	}
	return ""
}

// netMask is a secret drawn as asterisks.
// netMask hides a secret with a character the font draws: the German
// fonts have no '*', so the mask falls back to 'x' (a '.' is too small to
// count).
func netMask(f *FontRenderer, n int) string { return strings.Repeat(maskChar(f), n) }

func maskChar(f *FontRenderer) string {
	if f != nil {
		for _, c := range []string{"*", "x"} {
			if w, _ := f.Measure(c); w > 0 {
				return c
			}
		}
	}
	return "*"
}

// [deviation] The multiplayer screens are the port's layout on the
// MAINMENU parchment (server, secret and name instead of the service
// provider list; one cycling player-count button), not the original's
// DirectPlay dialogs the original.
func buildNetMenu(r *Renderer, out *MenuLayout, st *MenuState, tdb func(uint32, string) string) {
	lang := i18n.Fallback
	var medium, small *FontRenderer
	if r != nil {
		lang, medium, small = r.TextLang(), r.medium, r.small
	}
	heading := func(text string) MenuLabel {
		return MenuLabel{Rect: image.Rect(230, 225, 565, 254), Text: text, FontSize: 18, Align: AlignCenter, Color: menuColorHeading}
	}
	n := &st.Net
	if n.EditField != BtnNone {
		// The edit box (the save screen's INPUT1): prompt, field, OK and
		// Back.
		text := n.EditText
		if n.EditField == BtnNetSecret {
			if !n.ShowSecret {
				text = netMask(small, len(text)) // the INPUT1 field's font
			}
		}
		title := tdb(66, "Multi-player mode")
		switch st.Screen {
		case MenuNetCreate:
			title = tdb(108, "New Session")
		case MenuNetSave:
			title = tdb(71, "Save game")
		}
		out.Labels = []MenuLabel{heading(title)}
		out.Input = &MenuInput{
			Prompt: netEditPrompt(tdb, lang, n.EditField),
			Text:   text,
			Sprite: MenuSprite{Name: "INPUT1", Frame: 0, X: 227, Y: 320},
			Rect:   image.Rect(256, 332, 556, 372),
		}
		out.Buttons = []MenuButton{
			{ID: BtnOK, Rect: image.Rect(240, 420, 360, 443), Label: tdb(181, "OK"), FontSize: 14, Align: AlignCenter},
			{ID: BtnBack, Rect: image.Rect(420, 420, 540, 443), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter},
		}
		// The server and secret are long and usually pasted: a Paste
		// button beside the secret's Show / Hide (Ctrl+V works in every
		// edit box).
		paste := image.Rect(256, 380, 556, 402)
		if n.EditField == BtnNetSecret {
			label := i18n.Text(lang, i18n.NetShowSecret)
			if n.ShowSecret {
				label = i18n.Text(lang, i18n.NetHideSecret)
			}
			out.Buttons = append(out.Buttons, MenuButton{ID: BtnNetShowSecret, Rect: image.Rect(256, 380, 402, 402),
				Label: label, FontSize: 14, Align: AlignCenter})
			paste.Min.X = 410
		}
		if n.EditField == BtnNetServer || n.EditField == BtnNetSecret {
			out.Buttons = append(out.Buttons, MenuButton{ID: BtnNetPaste, Rect: paste,
				Label: i18n.Text(lang, i18n.NetPaste), FontSize: 14, Align: AlignCenter})
		}
		return
	}
	// Label rows: the values start after the widest label (the labels'
	// widths differ per language), the value is shortened to fit.
	type netRow struct {
		label string
		id    MenuButtonID
		value string
	}
	var rows []netRow
	row := func(_ int, label string, id MenuButtonID, value string) {
		rows = append(rows, netRow{label, id, value})
	}
	emitRows := func(y0, step int) {
		const x0, x1 = 205, 600
		vx := 400
		if medium != nil {
			w := 0
			for _, r := range rows {
				lw, _ := medium.Measure(r.label)
				w = max(w, lw)
			}
			vx = min(max(x0+w+14, 330), 470)
		}
		for i, r := range rows {
			y := y0 + step*i
			out.Labels = append(out.Labels, MenuLabel{Rect: image.Rect(x0, y, vx-4, y+28), Text: r.label, FontSize: 14, Align: AlignLeft, Color: menuColorNormal})
			out.Buttons = append(out.Buttons, MenuButton{ID: r.id, Rect: image.Rect(vx, y, x1, y+28),
				Label: fitText(medium, r.value, x1-vx-4), FontSize: 14, Align: AlignLeft, Disabled: n.Busy})
		}
	}
	switch st.Screen {
	case MenuNetConnect:
		out.Labels = []MenuLabel{heading(tdb(66, "Multi-player mode"))}
		secret := "-"
		if n.SecretSet {
			secret = netMask(medium, 8)
		}
		value := func(s string) string {
			if s == "" {
				return "-"
			}
			return s
		}
		row(285, i18n.Text(lang, i18n.NetServer), BtnNetServer, value(n.Server))
		row(320, i18n.Text(lang, i18n.NetSecret), BtnNetSecret, secret)
		row(355, tdb(91, "What is your name?"), BtnNetName, value(n.Name))
		emitRows(285, 35)
		out.Buttons = append(out.Buttons,
			MenuButton{ID: BtnBack, Rect: image.Rect(230, 470, 370, 500), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter},
			MenuButton{ID: BtnNetConnect, Rect: image.Rect(410, 470, 570, 500), Label: tdb(92, "Next"), FontSize: 14, Align: AlignCenter, Disabled: n.Busy},
		)

	case MenuNetSessions:
		out.Labels = []MenuLabel{heading(tdb(100, "Select session"))}
		items := make([]string, len(n.Sessions))
		for i, s := range n.Sessions {
			items[i] = fmt.Sprintf("%s  (%d/%d)", s.Name, s.Players, s.Max)
			if s.Rejoin || s.OpenFaction >= 0 {
				items[i] = s.Name + "  " + s.RejoinLabel
			}
		}
		out.List = &MenuList{
			Rect:       image.Rect(265, 280, 550, 424),
			Items:      items,
			Scroll:     st.SaveScroll,
			Selected:   st.SaveSelected,
			RowHeight:  16,
			ThumbTrack: image.Rect(556, 280, 588, 424),
		}
		out.Buttons = []MenuButton{
			{ID: BtnNetSearch, Rect: image.Rect(230, 435, 395, 462), Label: tdb(101, "Search"), FontSize: 14, Align: AlignCenter, Disabled: n.Busy},
			{ID: BtnNetNew, Rect: image.Rect(400, 435, 570, 462), Label: tdb(108, "New Session"), FontSize: 14, Align: AlignCenter, Disabled: n.Busy},
		}
		if n.Storage {
			// [deviation] The server's saves (B.11): Load game beside Back.
			out.Buttons = append(out.Buttons,
				MenuButton{ID: BtnNetSaves, Rect: image.Rect(230, 475, 395, 500), Label: tdb(67, "Load game"), FontSize: 14, Align: AlignCenter, Disabled: n.Busy},
				MenuButton{ID: BtnBack, Rect: image.Rect(400, 475, 570, 500), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter})
		} else {
			out.Buttons = append(out.Buttons, MenuButton{ID: BtnBack, Rect: image.Rect(340, 475, 460, 500), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter})
		}

	case MenuNetSaves:
		out.Labels = []MenuLabel{heading(tdb(67, "Load game"))}
		items := make([]string, len(n.Saves))
		for i, sv := range n.Saves {
			items[i] = sv.Text
		}
		out.List = &MenuList{
			Rect:       image.Rect(215, 270, 550, 424),
			Items:      items,
			Scroll:     st.SaveScroll,
			Selected:   st.SaveSelected,
			RowHeight:  16,
			ThumbTrack: image.Rect(556, 270, 588, 424),
		}
		picked := st.SaveSelected < 0 || st.SaveSelected >= len(n.Saves) || n.Busy
		out.Buttons = []MenuButton{
			{ID: BtnNetLoad, Rect: image.Rect(230, 435, 395, 462), Label: tdb(67, "Load game"), FontSize: 14, Align: AlignCenter, Disabled: picked},
			{ID: BtnNetDelete, Rect: image.Rect(400, 435, 570, 462), Label: tdb(323, "Delete Savegame"), FontSize: 14, Align: AlignCenter, Disabled: picked},
			{ID: BtnBack, Rect: image.Rect(340, 475, 460, 500), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter},
		}

	case MenuNetCreate:
		out.Labels = []MenuLabel{heading(tdb(108, "New Session"))}
		name := n.SessionName
		if name == "" {
			name = "-"
		}
		row(270, tdb(109, "Name of Session"), BtnNetSessionName, name)
		row(300, tdb(110, "Number of players"), BtnNetPlayers, fmt.Sprint(n.Players))
		row(330, tdb(301, "Size of world:"), BtnInfSize, worldSizeText(tdb, st.InfSize))
		row(360, tdb(302, "Raw material:"), BtnInfRaw, rawText(tdb, st.InfDensity))
		row(390, tdb(303, "Techlevel:"), BtnInfTech, levelText(tdb, st.InfTech))
		row(420, tdb(304, "Stock:"), BtnInfStock, levelText(tdb, st.InfWealth))
		emitRows(268, 30)
		out.Buttons = append(out.Buttons,
			MenuButton{ID: BtnBack, Rect: image.Rect(230, 470, 370, 500), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter},
			MenuButton{ID: BtnOK, Rect: image.Rect(410, 470, 570, 500), Label: tdb(181, "OK"), FontSize: 14, Align: AlignCenter, Disabled: n.Busy},
		)

	case MenuNetLobby:
		buildNetLobby(r, out, st, tdb, lang)
	}
}

// buildNetLobby is the lobby room: the nation picker (DV.tdb 113), the
// seated players, the world parameters, the player-count line (DV.tdb
// 123/124), the text list and chat line and Back / Ready / Start game
// (DV.tdb 115, the host's).
func buildNetLobby(r *Renderer, out *MenuLayout, st *MenuState, tdb func(uint32, string) string, lang string) {
	lb := &st.Net.Lobby
	var small *FontRenderer
	if r != nil {
		small = r.small
	}
	out.Labels = []MenuLabel{
		{Rect: image.Rect(205, 210, 595, 230), Text: lb.Name, FontSize: 14, Align: AlignCenter, Color: menuColorHeading},
		{Rect: image.Rect(205, 232, 595, 252), Text: tdb(113, "Choose your nation"), FontSize: 14, Align: AlignCenter, Color: menuColorNormal},
	}
	taken := [3]bool{}
	seated := [3]bool{}
	for _, s := range lb.Slots {
		if s.Faction >= 0 && s.Faction < 3 {
			seated[s.Faction] = true
			if !s.You {
				taken[s.Faction] = true
			}
		}
	}
	for f := 0; f < 3; f++ {
		x := 205 + 130*f
		out.Buttons = append(out.Buttons, MenuButton{ID: BtnNetFaction0 + MenuButtonID(f), Rect: image.Rect(x, 254, x+130, 276),
			Label: NetFactionName(tdb, f), FontSize: 14, Align: AlignCenter, Disabled: taken[f] || lb.Resume != nil && !lb.Resume.has(f),
			Selected: lb.Faction == f})
	}
	for i, s := range lb.Slots {
		y := 282 + 15*i
		name := s.Name
		if s.Host {
			name += " (" + i18n.Text(lang, i18n.NetHost) + ")"
		}
		c := menuColorNormal
		if s.You {
			c = menuColorHeading
		}
		ready := ""
		if s.Ready {
			ready = i18n.Text(lang, i18n.NetReady)
		}
		out.Labels = append(out.Labels,
			MenuLabel{Rect: image.Rect(210, y, 400, y+14), Text: fitText(small, name, 188), FontSize: 7, Align: AlignLeft, Color: c},
			MenuLabel{Rect: image.Rect(400, y, 500, y+14), Text: NetFactionName(tdb, s.Faction), FontSize: 7, Align: AlignLeft, Color: c},
			MenuLabel{Rect: image.Rect(500, y, 595, y+14), Text: ready, FontSize: 7, Align: AlignLeft, Color: c},
		)
	}
	if r := lb.Resume; r != nil {
		// [deviation] A resume lobby (B.11): the save's name, and per saved
		// nation nobody picked the toggle between the computer and
		// waiting for a player (the host's; a label for the others).
		out.Labels = append(out.Labels, MenuLabel{Rect: image.Rect(210, 328, 590, 342), Text: fitText(small, r.Save, 380),
			FontSize: 7, Align: AlignLeft, Color: menuColorHeading})
		x := 210
		for _, f := range r.Factions {
			if f < 0 || f > 2 || seated[f] {
				continue
			}
			rect := image.Rect(x, 342, x+185, 358)
			if lb.Host {
				out.Buttons = append(out.Buttons, MenuButton{ID: BtnNetSeat0 + MenuButtonID(f), Rect: rect,
					Label: r.SeatLabels[f], FontSize: 7, Align: AlignCenter})
			} else {
				out.Labels = append(out.Labels, MenuLabel{Rect: rect, Text: r.SeatLabels[f], FontSize: 7, Align: AlignLeft, Color: menuColorNormal})
			}
			x += 190
		}
	} else {
		params := [][2]string{
			{tdb(301, "Size of world:"), worldSizeText(tdb, lb.Size)},
			{tdb(302, "Raw material:"), rawText(tdb, lb.Density)},
			{tdb(303, "Techlevel:"), levelText(tdb, lb.Tech)},
			{tdb(304, "Stock:"), levelText(tdb, lb.Wealth)},
		}
		for i, p := range params {
			x, y := 210+195*(i%2), 330+14*(i/2)
			out.Labels = append(out.Labels, MenuLabel{Rect: image.Rect(x, y, x+190, y+14), Text: p[0] + " " + p[1], FontSize: 7, Align: AlignLeft, Color: menuColorNormal})
		}
	}
	status := tdb(124, "All players complete!")
	if missing := lb.Max - len(lb.Slots); missing > 0 && !(lb.Resume != nil && lb.CanStart) {
		status = strings.Replace(tdb(123, "Wait for %d player"), "%d", fmt.Sprint(missing), 1)
	}
	out.Labels = append(out.Labels, MenuLabel{Rect: image.Rect(205, 360, 595, 376), Text: status, FontSize: 7, Align: AlignCenter, Color: menuColorHeading})

	logRect := image.Rect(210, 380, 580, 446)
	var lines []string
	step := 12
	if small != nil {
		for _, l := range st.Net.Log {
			wl, s := small.WrapLines(l, logRect.Dx())
			lines = append(lines, wl...)
			if s > 0 {
				step = s
			}
		}
	} else {
		lines = append(lines, st.Net.Log...)
	}
	maxScroll := max(0, len(lines)-logRect.Dy()/step)
	out.Wrapped = &MenuWrapped{Rect: logRect, Lines: lines, Step: step, Scroll: clampScroll(st.BriefingScroll, maxScroll), MaxScroll: maxScroll}
	st.BriefingMaxLines = maxScroll
	out.Input = &MenuInput{Prompt: tdb(121, "Chat"), Text: st.Net.Chat, Rect: image.Rect(210, 466, 590, 482)}

	readyLabel := i18n.Text(lang, i18n.NetReady)
	if lb.Ready {
		readyLabel = i18n.Text(lang, i18n.NetNotReady)
	}
	// Two rows: Ready and the host's Start game, then Back (the German
	// labels do not fit three to a row).
	readyRect := image.Rect(205, 486, 595, 508)
	if lb.Host {
		readyRect.Max.X = 400
		out.Buttons = append(out.Buttons, MenuButton{ID: BtnNetStart, Rect: image.Rect(400, 486, 595, 508),
			Label: tdb(115, "Start game"), FontSize: 14, Align: AlignCenter, Disabled: !lb.CanStart})
	}
	out.Buttons = append(out.Buttons,
		MenuButton{ID: BtnNetReady, Rect: readyRect, Label: readyLabel, FontSize: 14, Align: AlignCenter, Disabled: lb.Faction < 0},
		MenuButton{ID: BtnBack, Rect: image.Rect(340, 510, 460, 532), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter},
	)
}

func clampScroll(v, maxScroll int) int {
	return min(max(v, 0), maxScroll)
}

// worldSizeText, rawText and levelText are the original's value labels.
func worldSizeText(tdb func(uint32, string) string, size int) string {
	switch size {
	case 7:
		return tdb(294, "Small")
	case 9:
		return tdb(296, "Large")
	}
	return tdb(295, "Medium")
}

func rawText(tdb func(uint32, string) string, v int) string {
	return []string{tdb(297, "Little"), tdb(295, "Medium"), tdb(298, "Much")}[clamp012(v)]
}

func levelText(tdb func(uint32, string) string, v int) string {
	return []string{tdb(299, "Low"), tdb(295, "Medium"), tdb(300, "High")}[clamp012(v)]
}
