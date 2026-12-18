package assets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The original game is one AN.exe for every language: an install's Data/
// is its language. The port expects one complete GOG install per
// language under original/<lang>/ and lists an install only if it passes
// the cheap checks in CheckInstall.

// ExeSHA256 pins the supported AN.exe build: the English and German GOG
// installs ship this same file.
const ExeSHA256 = "d58e6b895944915cd6f8ced82f70f7c516f07ac92d567b369afe4982b6d5e060"

// GameplaySHA256 pins the install's gameplay bytes (GameplayDigest): equal
// for the English and German GOG installs. Another value means another game
// revision, not another language.
const GameplaySHA256 = "9317019cd9343e8f62d9fe1675c09fac648c3224fbb1776b8f98b2a472c34b2f"

// FactionDirs are the faction subdirectories of Data/ (order).
var FactionDirs = [...]string{"Amazons", "Pimons", "Sajiki"}

// requiredData lists every Data/ file the port loads unconditionally, apart
// from the faction directories and the .dvm maps the .mdb records name.
var requiredData = []string{
	"dv.odb", "dv.wdb", "dv.gd", "dv.OD", "DV.tdb", "Mentor.tdb", "mainmenu.gd",
	"dv7pts2.dvf", "dv10pt.dvf", "dv10pta.dvf", "dv14pt.dvf", "dv18pt.dvf",
	"gelbgras.os", "gruenwald.os", "rock.os", "schnee.os", "waldboden.os", "weg.os", "wiese.os",
	"wasser1.os", "wasser2.os", "wasser3.os", "wasser4.os",
	"transition1.os", "transition2.os", "transition3.os", "transition4.os",
}

// optionalData is media the port plays when present; a missing one is a
// warning, not a rejection.
var optionalData = []string{"Sound", "intro.avi", "outro-am.avi", "outro-pi.avi", "outro-sa.avi"}

// Install is one checked game install.
type Install struct {
	// Lang is the install's language code (en, de, ...): the folder name
	// under an installs directory, or for an install chosen by its path
	// (InstallAt) the language of its DV.tdb.
	Lang string
	// TextLang is the language recognised from DV.tdb ("" when unknown).
	// Only the port's own strings use it; the simulation never does.
	TextLang string
	Root     string // the install, e.g. original/de
	Data     string // its Data/ directory, as found on disk
	Bin      string // its Bin/ directory, as found on disk
	// Warnings are non-fatal findings (missing optional media, a folder
	// name that disagrees with TextLang).
	Warnings []string
}

// Exe is the install's AN.exe.
func (in Install) Exe() string { return ResolvePath(filepath.Join(in.Bin, "AN.exe")) }

// TextCode is the language of the install's text: TextLang when DV.tdb was
// recognised, else the folder name.
func (in Install) TextCode() string {
	if in.TextLang != "" {
		return in.TextLang
	}
	return in.Lang
}

// RejectedInstall is a directory that failed CheckInstall.
type RejectedInstall struct {
	Lang, Root string
	Err        error
}

// DiscoverInstalls checks every subdirectory of dir and returns the valid
// installs sorted by folder name, and the rejected ones with their reasons.
func DiscoverInstalls(dir string) ([]Install, []RejectedInstall) {
	entries, err := os.ReadDir(ResolvePath(dir))
	if err != nil {
		return nil, []RejectedInstall{{Root: dir, Err: err}}
	}
	var ok []Install
	var bad []RejectedInstall
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		root := filepath.Join(ResolvePath(dir), e.Name())
		in, err := CheckInstall(root)
		if err != nil {
			bad = append(bad, RejectedInstall{Lang: e.Name(), Root: root, Err: err})
			continue
		}
		if in.TextLang != "" && in.TextLang != in.Lang {
			in.Warnings = append(in.Warnings, fmt.Sprintf("folder %q holds %q text (DV.tdb)", in.Lang, in.TextLang))
		}
		ok = append(ok, in)
	}
	sort.Slice(ok, func(i, j int) bool { return ok[i].Lang < ok[j].Lang })
	return ok, bad
}

// CheckInstall runs the startup checks on one install root: the pinned
// AN.exe, every required file, the small tables loading, dv.OD's sprite
// names present in dv.gd, and the pinned gameplay bytes. It reads about 2
// MB; dv.gd's frames are never read.
func CheckInstall(root string) (Install, error) {
	in := Install{Lang: filepath.Base(root), Root: root,
		Data: ResolvePath(filepath.Join(root, "Data")), Bin: ResolvePath(filepath.Join(root, "Bin"))}
	exe, err := os.ReadFile(in.Exe())
	if err != nil {
		return in, fmt.Errorf("Bin/AN.exe: %w", err)
	}
	if sum := sha256.Sum256(exe); hex.EncodeToString(sum[:]) != ExeSHA256 {
		return in, fmt.Errorf("Bin/AN.exe is not the supported build (SHA-256 %x)", sum[:8])
	}

	var missing []string
	need := func(rel string) {
		if _, err := os.Stat(ResolvePath(filepath.Join(in.Data, rel))); err != nil {
			missing = append(missing, "Data/"+rel)
		}
	}
	for _, f := range requiredData {
		need(f)
	}
	for _, d := range FactionDirs {
		for _, f := range []string{"interface.gd", "interface.OD", "DV.idb"} {
			need(filepath.Join(d, f))
		}
	}
	for _, f := range CampaignFiles {
		need(f)
	}
	if len(missing) > 0 {
		return in, fmt.Errorf("missing %s", strings.Join(missing, ", "))
	}
	data := func(rel ...string) string { return ResolvePath(filepath.Join(append([]string{in.Data}, rel...)...)) }

	// The small tables load.
	tdb, err := LoadTextTable(data("DV.tdb"))
	if err != nil {
		return in, err
	}
	in.TextLang = TextLanguage(tdb)
	if _, err := LoadTextTable(data("Mentor.tdb")); err != nil {
		return in, err
	}
	if _, err := LoadODB(data("dv.odb")); err != nil {
		return in, err
	}
	if _, err := LoadWDB(data("dv.wdb")); err != nil {
		return in, err
	}
	for _, f := range []string{"dv7pts2.dvf", "dv10pt.dvf", "dv10pta.dvf", "dv14pt.dvf", "dv18pt.dvf"} {
		if _, err := LoadFont(data(f)); err != nil {
			return in, err
		}
	}
	for _, d := range FactionDirs {
		if _, err := LoadInfoTable(data(d, "DV.idb")); err != nil {
			return in, err
		}
		if _, err := LoadGDIndex(data(d, "interface.gd")); err != nil {
			return in, err
		}
	}
	if _, err := LoadGDIndex(data("mainmenu.gd")); err != nil {
		return in, err
	}
	var maps []string
	for _, f := range CampaignFiles {
		m, err := LoadMDB(data(f))
		if err != nil {
			return in, err
		}
		for _, r := range m.Records {
			if r.MapFile != "" {
				maps = append(maps, r.MapFile)
			}
		}
	}
	for _, f := range maps {
		need(f)
	}
	if len(missing) > 0 {
		return in, fmt.Errorf("missing %s", strings.Join(missing, ", "))
	}

	// dv.OD and dv.gd are one art revision: every name the one uses must be
	// in the other (the English and German revisions differ).
	od, err := LoadDVOD(data("dv.OD"))
	if err != nil {
		return in, err
	}
	gd, err := LoadGDIndex(data("dv.gd"))
	if err != nil {
		return in, err
	}
	have := make(map[string]bool, len(gd.Entries))
	for _, e := range gd.Entries {
		if e.Flags == 0 {
			have[e.Name] = true
		}
	}
	if n, first := od.missingSprites(have); n > 0 {
		return in, fmt.Errorf("dv.OD names %d sprites dv.gd lacks (first %q): dv.OD and dv.gd come from different installs", n, first)
	}

	digest, err := GameplayDigest(in.Data)
	if err != nil {
		return in, err
	}
	if digest != GameplaySHA256 {
		return in, fmt.Errorf("gameplay data is not the supported revision (digest %.16s)", digest)
	}

	for _, f := range optionalData {
		if _, err := os.Stat(data(f)); err != nil {
			in.Warnings = append(in.Warnings, "no Data/"+f+" (played without it)")
		}
	}
	return in, nil
}

// InstallAt checks an install the player chose by its path, such as the
// game's own installation folder. Its language is the one its DV.tdb holds;
// only when that is not recognised does the folder name stand in.
func InstallAt(root string) (Install, error) {
	in, err := CheckInstall(root)
	if err != nil {
		return in, err
	}
	if in.TextLang != "" {
		in.Lang = in.TextLang
	} else {
		in.Lang = strings.ToLower(in.Lang)
	}
	return in, nil
}

// missingSprites counts the sprite names the table uses (record names,
// animation sets, building layers, doors) that have is missing.
func (d *DVOD) missingSprites(have map[string]bool) (int, string) {
	n, first := 0, ""
	miss := func(name string) {
		if name != "" && !have[name] {
			if n == 0 {
				first = name
			}
			n++
		}
	}
	for _, k := range d.order {
		miss(d.names[k])
		if t := d.anims[k]; t != nil {
			for _, set := range t.Name {
				for _, name := range set {
					miss(name)
				}
			}
		}
		for _, set := range d.layers[k] {
			for _, l := range set {
				miss(l.Name)
			}
		}
	}
	return n, first
}

// textLanguages recognises an install's language by DV.tdb id 75 (the
// menus' "Back" button), stored as Windows-1252 bytes.
var textLanguages = map[string]string{
	"Back":      "en",
	"Zur\xfcck": "de",
}

// TextLanguage is the language of a DV.tdb, or "" when it is not known.
func TextLanguage(t *TextTable) string {
	s, _ := t.Text(75)
	return textLanguages[s]
}

// GameplayDigest hashes the install's gameplay bytes: dv.odb outside the
// object name +0x14C..+0x18C, the .mdb records outside their text
// +0x04..+0xA08, the faction DV.idb outside name and description
// +0x14..+0xD4, and dv.wdb, the .os tile sets and the .dvm maps whole. Text
// differs per language; everything here must not.
func GameplayDigest(dataDir string) (string, error) {
	h := sha256.New()
	add := func(name string, stride, from, to int) error {
		b, err := os.ReadFile(ResolvePath(filepath.Join(dataDir, name)))
		if err != nil {
			return err
		}
		if stride > 0 {
			if len(b)%stride != 0 {
				return fmt.Errorf("%s: size %d is not a multiple of %d", name, len(b), stride)
			}
			b = bytes.Clone(b)
			for r := 0; r < len(b); r += stride {
				clear(b[r+from : r+to])
			}
		}
		fmt.Fprintf(h, "%s\x00%d\x00", strings.ToLower(filepath.ToSlash(name)), len(b))
		h.Write(b)
		return nil
	}
	var errs []error
	errs = append(errs, add("dv.odb", odbRecordSize, 0x14C, 0x18C))
	for _, f := range CampaignFiles {
		errs = append(errs, add(f, missionStride, 0x04, 0xA08))
	}
	for _, d := range FactionDirs {
		errs = append(errs, add(filepath.Join(d, "DV.idb"), idbRecordSize, 0x14, 0xD4))
	}
	errs = append(errs, add("dv.wdb", 0, 0, 0))
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return "", err
	}
	var whole []string
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if !e.IsDir() && (ext == ".os" || ext == ".dvm") {
			whole = append(whole, e.Name())
		}
	}
	sort.Slice(whole, func(i, j int) bool { return strings.ToLower(whole[i]) < strings.ToLower(whole[j]) })
	for _, f := range whole {
		errs = append(errs, add(f, 0, 0, 0))
	}
	if err := errors.Join(errs...); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
