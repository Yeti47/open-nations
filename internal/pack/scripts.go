package pack

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Sim scripts in packs: every scripts/*.star file is a Starlark module,
// loaded by internal/script. Their bytes join the digest.
// [enhancement] sim_scripts

// ScriptAPI is the script API level; it joins the digest, so peers with
// different hosts never meet.
const ScriptAPI = 2

// maxScriptFile is a script file's size limit in bytes.
const maxScriptFile = 1 << 20

// ScriptFile is one module of a pack.
type ScriptFile struct {
	Pack string // pack id
	Name string // file name in scripts/, the load() name
	Path string // absolute
	Src  []byte
}

// scriptFiles reads p's scripts/*.star in lexical order.
func (l *loader) scriptFiles(p *Pack) {
	dir := filepath.Join(p.Dir, "scripts")
	ents, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			*l.errs = append(*l.errs, fmt.Errorf("%s/scripts: %w", p.ID, err))
		}
		return
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".star") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, n := range names {
		path := filepath.Join(dir, n)
		src, err := os.ReadFile(path)
		switch {
		case err != nil:
			*l.errs = append(*l.errs, fmt.Errorf("%s/scripts/%s: %w", p.ID, n, err))
		case len(src) > maxScriptFile:
			*l.errs = append(*l.errs, fmt.Errorf("%s/scripts/%s: %d bytes, at most %d", p.ID, n, len(src), maxScriptFile))
		default:
			l.scripts = append(l.scripts, ScriptFile{Pack: p.ID, Name: n, Path: path, Src: src})
		}
	}
}

// otherMessages fills message keys missing in the install language from
// the pack's other text files, in lexical order. Their other content (and
// any error in it) is fallbackNames' business.
func (l *loader) otherMessages(p *Pack, lang string) {
	ents, _ := os.ReadDir(filepath.Join(p.Dir, "text"))
	var names []string
	for _, e := range ents {
		ext := filepath.Ext(e.Name())
		if code := strings.TrimSuffix(e.Name(), ext); !e.IsDir() && code != strings.ToLower(lang) &&
			(ext == ".yaml" || ext == ".yml" || ext == ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, n := range names {
		d, err := parseFile(filepath.Join(p.Dir, "text", n), p.ID+"/text/"+n)
		if err != nil {
			continue
		}
		var ignored Errors
		scratch := &loader{base: l.base, m: newOverlays(), errs: &ignored, pack: l.pack, ids: l.ids,
			customs: l.customs, customWeapons: l.customWeapons, customResearch: l.customResearch,
			messages: l.messages, fallback: true}
		scratch.text(d)
	}
}

// appendScripts appends the script files and the API level to the digest
// input; nothing without scripts.
func appendScripts(b []byte, files []ScriptFile) []byte {
	if len(files) == 0 {
		return b
	}
	b = append(b, "scripts"...)
	b = binary.LittleEndian.AppendUint32(b, ScriptAPI)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(files)))
	for _, f := range files {
		for _, s := range []string{f.Pack, f.Name} {
			b = binary.LittleEndian.AppendUint32(b, uint32(len(s)))
			b = append(b, s...)
		}
		b = binary.LittleEndian.AppendUint32(b, uint32(len(f.Src)))
		b = append(b, f.Src...)
	}
	return b
}
