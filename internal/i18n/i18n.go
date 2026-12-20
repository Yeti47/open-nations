// Package i18n holds the port's own user-visible strings: the few the original
// game doesn't have. Everything the original shows comes from the install's
// DV.tdb instead; use a DV.tdb id whenever one exists. Strings are
// Windows-1252 bytes, like every original string, so the original fonts draw
// them. Logs and debug output stay English.
package i18n

// Key names a port-only string.
type Key string

const (
	// Language is the settings button and the picker's heading.
	Language Key = "language"

	// Menu notices: the port's own failures and gaps, shown on the menu's
	// notice line. The cause goes to the log (English), not here.
	SettingsSessionOnly    Key = "settings.session-only"
	SettingsNotSaved       Key = "settings.not-saved"
	DeleteFailed           Key = "save.delete-failed"
	LoadFailed             Key = "save.load-failed"
	CampaignLoadFailed     Key = "campaign.load-failed"
	StartFailed            Key = "mission.start-failed"
	RestartFailed          Key = "mission.restart-failed"
	NoBriefing             Key = "mission.no-briefing"
	CampaignComplete       Key = "campaign.complete"
	MultiplayerUnavailable Key = "multiplayer.unavailable"

	// Multiplayer: the port's lobby has no DV.tdb text for the relay
	// server, the secret and the ready flag; the original's own
	// session strings (DV.tdb 91-124, 194-201) are used wherever one
	// fits.
	NetServer        Key = "multiplayer.server"
	NetSecret        Key = "multiplayer.secret"
	NetReady         Key = "multiplayer.ready"
	NetNotReady      Key = "multiplayer.not-ready"
	NetHost          Key = "multiplayer.host"
	NetConnecting    Key = "multiplayer.connecting"
	NetNeedName      Key = "multiplayer.need-name"
	NetNeedServer    Key = "multiplayer.need-server"
	NetInsecure      Key = "multiplayer.insecure"
	NetRefused       Key = "multiplayer.refused"
	NetMismatch      Key = "multiplayer.mismatch"
	NetFull          Key = "multiplayer.full"
	NetStarted       Key = "multiplayer.started"
	NetLost          Key = "multiplayer.lost"
	NetDesync        Key = "multiplayer.desync"
	NetDropped       Key = "multiplayer.dropped"
	NetNotSaved      Key = "multiplayer.not-saved"
	NetUnavailable   Key = "multiplayer.in-network-game"
	NetWaiting       Key = "multiplayer.waiting"
	NetTakenOver     Key = "multiplayer.taken-over"
	NetReconnecting  Key = "multiplayer.reconnecting"
	NetRejoin        Key = "multiplayer.rejoin"
	NetRejoinRefused Key = "multiplayer.rejoin-refused"
	NetShowSecret    Key = "multiplayer.show-secret"
	NetHideSecret    Key = "multiplayer.hide-secret"
	// NetPaste pastes the clipboard into the edit box.
	NetPaste Key = "multiplayer.paste"
	// NetPasteFailed: the clipboard could not be read.
	NetPasteFailed Key = "multiplayer.paste-failed"
	// Server-side saves (B.11): a save that failed, a resumed game's open
	// seat in the session list, and a resume lobby's empty-seat toggle
	// (the nation's name, then the computer or waiting for a player).
	NetSaveFailed        Key = "multiplayer.save-failed"
	NetOpenSeat          Key = "multiplayer.open-seat"
	NetSeatAI            Key = "multiplayer.seat-ai"
	NetSeatWait          Key = "multiplayer.seat-wait"
	NetAutosave          Key = "multiplayer.autosave"
	PrintUnavailable     Key = "print.unavailable"
	LanguageSwitchFailed Key = "language.switch-failed"
	LanguageNotSaved     Key = "language.not-saved"

	// Enhancements: the port's opt-in additions have no DV.tdb text.
	Enhancements      Key = "enhance.title"
	EnhanceWideView   Key = "enhance.wide-view"
	EnhanceUpscale    Key = "enhance.upscale"
	EnhanceScale      Key = "enhance.scale"
	EnhanceAuto       Key = "enhance.auto"
	EnhanceFullscreen Key = "enhance.fullscreen"
	EnhanceDragPan    Key = "enhance.drag_pan"
	// EnhanceMasterVolume labels the Sound > Enhancements slider.
	EnhanceMasterVolume Key = "enhance.master_volume"
	EnhanceWindow       Key = "enhance.window"
	// Scaler names are proper names, the same in every language.
	EnhanceXBR     Key = "enhance.scaler.xbr"
	EnhanceScale2x Key = "enhance.scaler.scale2x"

	// Content packs: the Settings screen and the refusals of a pack
	// set, a save or a session.
	ContentPacks      Key = "packs.title"
	SimScripts        Key = "packs.scripts"
	PacksNone         Key = "packs.none"
	PacksUp           Key = "packs.up"
	PacksDown         Key = "packs.down"
	PacksAuthors      Key = "packs.authors"
	PacksMissing      Key = "packs.missing"
	PacksRefused      Key = "packs.refused"
	PacksNotSaved     Key = "packs.not-saved"
	PacksSaveMismatch Key = "packs.save-mismatch"
	NetMismatchPacks  Key = "multiplayer.mismatch-packs"
	// OtherEarnings labels the finances panel's row of the gold sim
	// scripts paid through the city (earn), after the original's income.
	OtherEarnings Key = "finances.other-earnings"

	// The game folder window, shown when no install passes the checks and
	// from Settings > Language. It is drawn with the Go fonts, the
	// original's may not be there; SetupTitle is also the menu button.
	NoGameTitle        Key = "nogame.title"
	NoGameIntro        Key = "nogame.intro"
	NoGameBuy          Key = "nogame.buy"
	NoGameDisclaimer   Key = "nogame.disclaimer"
	NoGameGOG          Key = "nogame.gog"
	NoGameQuit         Key = "nogame.quit"
	SetupTitle         Key = "setup.title"
	SetupFolders       Key = "setup.folders"
	SetupNone          Key = "setup.none"
	SetupNotUsable     Key = "setup.not-usable"
	SetupShadowed      Key = "setup.shadowed"
	SetupFoundIn       Key = "setup.found"
	SetupRemove        Key = "setup.remove"
	SetupInput         Key = "setup.input"
	SetupAdd           Key = "setup.add"
	SetupBrowse        Key = "setup.browse"
	SetupBrowseTitle   Key = "setup.browse-title"
	SetupPaste         Key = "setup.paste"
	SetupStart         Key = "setup.start"
	SetupAdded         Key = "setup.added"
	SetupReplaced      Key = "setup.replaced"
	SetupAlreadyListed Key = "setup.already-listed"
	SetupNotSaved      Key = "setup.not-saved"
)

// Fallback is the language used when a string has no entry in the
// requested one.
const Fallback = "en"

var catalog = map[string]map[Key]string{
	"en": {
		Language:               "Language",
		SettingsSessionOnly:    "Settings changed for this session only",
		SettingsNotSaved:       "The settings could not be saved",
		DeleteFailed:           "The savegame could not be deleted",
		LoadFailed:             "The savegame could not be loaded",
		CampaignLoadFailed:     "The campaign could not be loaded",
		StartFailed:            "The mission could not be started",
		RestartFailed:          "The mission could not be restarted",
		NoBriefing:             "There is no mission briefing for this game",
		CampaignComplete:       "Campaign complete!",
		MultiplayerUnavailable: "Multi-player mode is not available yet",
		NetServer:              "Server:",
		NetSecret:              "Server secret:",
		NetReady:               "Ready",
		NetNotReady:            "Not ready",
		NetHost:                "Host",
		NetConnecting:          "Connecting ...",
		NetNeedName:            "Enter your name first",
		NetNeedServer:          "Enter the server address and secret first",
		NetInsecure:            "The server address must start with https:// (http:// only for this computer)",
		NetRefused:             "The server refused the secret",
		NetMismatch:            "The session uses another version of the game",
		NetFull:                "The session is full",
		NetStarted:             "The game has already started",
		NetLost:                "The connection to the server was lost",
		NetDesync:              "The game is out of sync and has been stopped",
		NetDropped:             "The game is paused: a player lost the connection",
		NetNotSaved:            "The multi-player settings could not be saved",
		NetUnavailable:         "Not available in a network game",
		NetWaiting:             "Waiting for %s (%d s to rejoin)",
		NetTakenOver:           "%s is now played by the computer",
		NetReconnecting:        "Connection lost - reconnecting ...",
		NetRejoin:              "(rejoin)",
		NetRejoinRefused:       "The game cannot be rejoined any more",
		NetShowSecret:          "Show",
		NetHideSecret:          "Hide",
		NetPaste:               "Paste",
		NetPasteFailed:         "The clipboard could not be read",
		NetSaveFailed:          "The server could not save the game",
		NetOpenSeat:            "(free seat)",
		NetSeatAI:              "%s: computer",
		NetSeatWait:            "%s: wait for a player",
		NetAutosave:            "autosave",
		PrintUnavailable:       "Printing is not available",
		LanguageSwitchFailed:   "The language could not be switched",
		LanguageNotSaved:       "The language choice could not be saved",
		Enhancements:           "Enhancements",
		EnhanceWideView:        "Wide view",
		EnhanceUpscale:         "Smooth textures",
		EnhanceScale:           "UI scale:",
		EnhanceAuto:            "Auto",
		EnhanceFullscreen:      "Fullscreen",
		EnhanceDragPan:         "Middle-drag panning",
		EnhanceMasterVolume:    "Master volume:",
		EnhanceWindow:          "Window",
		EnhanceXBR:             "xBR",
		EnhanceScale2x:         "Scale2x",
		ContentPacks:           "Content packs",
		SimScripts:             "Sim scripts",
		PacksNone:              "No content packs installed. Put them in:",
		PacksUp:                "Up",
		PacksDown:              "Down",
		PacksAuthors:           "By",
		PacksMissing:           "(not installed)",
		PacksRefused:           "The enabled content packs were refused",
		PacksNotSaved:          "The content pack choice could not be saved",
		PacksSaveMismatch:      "This save needs other content packs",
		NetMismatchPacks:       "The session uses other content packs",
		OtherEarnings:          "+ Other earnings:",
		NoGameTitle:            "The Alien Nations game files were not found",
		NoGameIntro:            "Open Nations is an unofficial fan reimplementation of Alien Nations (Die V\xf6lker, 1999). It contains no game content: to play, you need your own copy of the original game.",
		NoGameBuy:              "Buy Alien Nations on GOG and install it. Then add the installed game folder (the one with Bin and Data) below.",
		NoGameDisclaimer:       "Open Nations is not affiliated with or endorsed by the developers, publishers or rights holders of Alien Nations.",
		NoGameGOG:              "Alien Nations on GOG",
		NoGameQuit:             "Quit",
		SetupTitle:             "Game folders",
		SetupFolders:           "Alien Nations game folders:",
		SetupNone:              "none yet",
		SetupNotUsable:         "not usable",
		SetupShadowed:          "not used, another folder comes first",
		SetupFoundIn:           "found automatically",
		SetupRemove:            "Remove",
		SetupInput:             "Add a game folder: type or paste its path and press Enter, or browse for it.",
		SetupAdd:               "Add",
		SetupBrowse:            "Browse ...",
		SetupBrowseTitle:       "Choose the Alien Nations game folder",
		SetupPaste:             "Paste",
		SetupStart:             "Start",
		SetupAdded:             "Added: %s",
		SetupReplaced:          "The %s game folder was replaced",
		SetupAlreadyListed:     "This folder is already in the list",
		SetupNotSaved:          "The game folders could not be saved",
	},
	"de": {
		Language:               "Sprache",
		SettingsSessionOnly:    "Einstellungen gelten nur f\xfcr diese Sitzung",
		SettingsNotSaved:       "Die Einstellungen konnten nicht gespeichert werden",
		DeleteFailed:           "Der Spielstand konnte nicht gel\xf6scht werden",
		LoadFailed:             "Der Spielstand konnte nicht geladen werden",
		CampaignLoadFailed:     "Die Kampagne konnte nicht geladen werden",
		StartFailed:            "Die Mission konnte nicht gestartet werden",
		RestartFailed:          "Die Mission konnte nicht neu gestartet werden",
		NoBriefing:             "F\xfcr dieses Spiel gibt es keine Einsatzbesprechung",
		CampaignComplete:       "Kampagne abgeschlossen!",
		MultiplayerUnavailable: "Der Mehrspielermodus ist noch nicht verf\xfcgbar",
		NetServer:              "Server:",
		NetSecret:              "Server-Schl\xfcssel:",
		NetReady:               "Bereit",
		NetNotReady:            "Nicht bereit",
		NetHost:                "Gastgeber",
		NetConnecting:          "Verbinde ...",
		NetNeedName:            "Gib zuerst Deinen Namen ein",
		NetNeedServer:          "Gib zuerst die Serveradresse und den Schl\xfcssel ein",
		NetInsecure:            "Die Serveradresse muss mit https:// beginnen (http:// nur f\xfcr diesen Computer)",
		NetRefused:             "Der Server hat den Schl\xfcssel abgelehnt",
		NetMismatch:            "Die Session verwendet eine andere Version des Spiels",
		NetFull:                "Die Session ist voll",
		NetStarted:             "Das Spiel hat bereits begonnen",
		NetLost:                "Die Verbindung zum Server wurde unterbrochen",
		NetDesync:              "Das Spiel ist nicht mehr synchron und wurde angehalten",
		NetDropped:             "Das Spiel ist angehalten: ein Spieler hat die Verbindung verloren",
		NetNotSaved:            "Die Mehrspieler-Einstellungen konnten nicht gespeichert werden",
		NetUnavailable:         "Im Netzwerkspiel nicht verf\xfcgbar",
		NetWaiting:             "Warte auf %s (%d s zum Wiedereinstieg)",
		NetTakenOver:           "%s wird jetzt vom Computer gespielt",
		NetReconnecting:        "Verbindung verloren - verbinde neu ...",
		NetRejoin:              "(wieder einsteigen)",
		NetRejoinRefused:       "Das Spiel kann nicht mehr betreten werden",
		NetShowSecret:          "Anzeigen",
		NetHideSecret:          "Verbergen",
		NetPaste:               "Einf\xfcgen",
		NetPasteFailed:         "Die Zwischenablage konnte nicht gelesen werden",
		NetSaveFailed:          "Der Server konnte das Spiel nicht speichern",
		NetOpenSeat:            "(freier Platz)",
		NetSeatAI:              "%s: Computer",
		NetSeatWait:            "%s: auf Spieler warten",
		NetAutosave:            "automatisch",
		PrintUnavailable:       "Drucken ist nicht verf\xfcgbar",
		LanguageSwitchFailed:   "Die Sprache konnte nicht gewechselt werden",
		LanguageNotSaved:       "Die Sprachwahl konnte nicht gespeichert werden",
		Enhancements:           "Erweiterungen",
		EnhanceWideView:        "Breite Ansicht",
		EnhanceUpscale:         "Gegl\xe4ttete Texturen",
		EnhanceScale:           "Skalierung:",
		EnhanceAuto:            "Auto",
		EnhanceFullscreen:      "Vollbild",
		EnhanceDragPan:         "Ziehen mit Mausrad",
		EnhanceMasterVolume:    "Gesamtlautst\xe4rke:",
		EnhanceWindow:          "Fenster",
		EnhanceXBR:             "xBR",
		EnhanceScale2x:         "Scale2x",
		ContentPacks:           "Inhaltspakete",
		SimScripts:             "Sim-Skripte",
		PacksNone:              "Keine Inhaltspakete installiert. Lege sie hier ab:",
		PacksUp:                "Hoch",
		PacksDown:              "Runter",
		PacksAuthors:           "Von",
		PacksMissing:           "(nicht installiert)",
		PacksRefused:           "Die aktivierten Inhaltspakete wurden abgelehnt",
		PacksNotSaved:          "Die Wahl der Inhaltspakete konnte nicht gespeichert werden",
		PacksSaveMismatch:      "Dieser Spielstand braucht andere Inhaltspakete",
		NetMismatchPacks:       "Die Session verwendet andere Inhaltspakete",
		OtherEarnings:          "+ Sonstige Einnahmen:",
		NoGameTitle:            "Die Spieldateien von Die V\xf6lker wurden nicht gefunden",
		NoGameIntro:            "Open Nations ist eine inoffizielle Fan-Neuimplementierung von Die V\xf6lker (Alien Nations, 1999). Es enth\xe4lt keine Spielinhalte: Zum Spielen brauchst du dein eigenes Exemplar des Originalspiels.",
		NoGameBuy:              "Kaufe Die V\xf6lker bei GOG und installiere es. F\xfcge dann unten den installierten Spielordner hinzu (den mit Bin und Data).",
		NoGameDisclaimer:       "Open Nations steht in keiner Verbindung zu den Entwicklern, Publishern oder Rechteinhabern von Die V\xf6lker und wird nicht von ihnen unterst\xfctzt.",
		NoGameGOG:              "Die V\xf6lker bei GOG",
		NoGameQuit:             "Beenden",
		SetupTitle:             "Spielordner",
		SetupFolders:           "Spielordner von Die V\xf6lker:",
		SetupNone:              "noch keiner",
		SetupNotUsable:         "nicht verwendbar",
		SetupShadowed:          "nicht verwendet, ein anderer Ordner hat Vorrang",
		SetupFoundIn:           "automatisch gefunden",
		SetupRemove:            "Entfernen",
		SetupInput:             "Spielordner hinzuf\xfcgen: Pfad eingeben oder einf\xfcgen und Enter dr\xfccken, oder den Ordner ausw\xe4hlen.",
		SetupAdd:               "Hinzuf\xfcgen",
		SetupBrowse:            "Ausw\xe4hlen ...",
		SetupBrowseTitle:       "Spielordner von Die V\xf6lker w\xe4hlen",
		SetupPaste:             "Einf\xfcgen",
		SetupStart:             "Starten",
		SetupAdded:             "Hinzugef\xfcgt: %s",
		SetupReplaced:          "Der Spielordner f\xfcr %s wurde ersetzt",
		SetupAlreadyListed:     "Dieser Ordner ist schon in der Liste",
		SetupNotSaved:          "Die Spielordner konnten nicht gespeichert werden",
	},
}

// Text returns key in lang, falling back to English.
func Text(lang string, key Key) string {
	if s, ok := catalog[lang][key]; ok {
		return s
	}
	return catalog[Fallback][key]
}

// names are each language's name in itself, as the picker lists them.
var names = map[string]string{
	"en": "English",
	"de": "Deutsch",
}

// Name is a language's own name ("Deutsch"), or its code when unknown.
func Name(code string) string {
	if n, ok := names[code]; ok {
		return n
	}
	return code
}
