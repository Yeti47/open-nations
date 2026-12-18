// Package pack reads content packs: modder data that overrides fields of
// the original .odb/.wdb/.idb tables and their text. Packs are decoded
// from YAML (or JSON), validated, merged in their enabled order into
// copies of the tables, and hashed into the digest that saves and network
// games check. With no pack the tables are returned unchanged and the
// digest is empty.
package pack

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Format is the pack format this build reads; a newer one is refused.
const Format = 1

// Dir is the packs folder's name in the user data directory, next to
// Savegames.
const Dir = "Packs"

// Manifest is pack.yaml.
type Manifest struct {
	ID          string   `yaml:"id"`
	Name        string   `yaml:"name"`
	Version     string   `yaml:"version"`
	Format      int      `yaml:"format"`
	Authors     []string `yaml:"authors"`
	Description string   `yaml:"description"`
	Depends     []string `yaml:"depends"`
	Conflicts   []string `yaml:"conflicts"`
}

// Pack is a pack found on disk.
type Pack struct {
	// Dir is the pack's directory.
	Dir string
	Manifest
	// Err is why the pack cannot be used (a broken manifest); its ID is
	// then the directory name.
	Err error
}

// Ref names a pack and its version, as recorded in saves and hello.
type Ref struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

func (r Ref) String() string {
	if r.Version == "" {
		return r.ID
	}
	return r.ID + "@" + r.Version
}

var idPattern = regexp.MustCompile(`^[a-z0-9_]+$`)

// Discover lists the packs under root, sorted by id. A missing root is no
// packs; a directory without a manifest is not a pack.
func Discover(root string) []*Pack {
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []*Pack
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		path, rel, ok := findFile(dir, "pack")
		if !ok {
			continue
		}
		p := &Pack{Dir: dir}
		p.Err = p.readManifest(path, e.Name()+"/"+rel, e.Name())
		if p.ID == "" || p.Err != nil {
			p.ID = e.Name()
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Load reads the pack in dir (tests, tools); Err is the manifest's problem.
func Load(dir string) *Pack {
	p := &Pack{Dir: dir}
	path, rel, ok := findFile(dir, "pack")
	if !ok {
		p.ID, p.Err = filepath.Base(dir), fmt.Errorf("%s: no pack.yaml", filepath.Base(dir))
		return p
	}
	p.Err = p.readManifest(path, filepath.Base(dir)+"/"+rel, filepath.Base(dir))
	return p
}

// findFile is base.yaml, base.yml or base.json in dir (JSON is YAML).
func findFile(dir, base string) (path, rel string, ok bool) {
	for _, ext := range []string{".yaml", ".yml", ".json"} {
		p := filepath.Join(dir, base+ext)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, base + ext, true
		}
	}
	return "", "", false
}

func (p *Pack) readManifest(path, rel, dirName string) error {
	d, err := parseFile(path, rel)
	if err != nil {
		return err
	}
	if d.root == nil {
		return fmt.Errorf("%s: empty manifest", rel)
	}
	var errs Errors
	known := map[string]bool{"id": true, "name": true, "version": true, "format": true,
		"authors": true, "description": true, "depends": true, "conflicts": true}
	d.fields(d.root, &errs, known, func(key string, k, v *yaml.Node) {
		var target any
		switch key {
		case "id":
			target = &p.ID
		case "name":
			target = &p.Name
		case "version":
			target = &p.Version
		case "format":
			target = &p.Format
		case "authors":
			target = &p.Authors
		case "description":
			target = &p.Description
		case "depends":
			target = &p.Depends
		case "conflicts":
			target = &p.Conflicts
		}
		if err := v.Decode(target); err != nil {
			errs.add(d.at(v), "%s: %v", key, unwrapYAML(err))
		}
	})
	at := pos{rel, d.root.Line}
	switch {
	case !idPattern.MatchString(p.ID):
		errs.add(at, "id %q must match [a-z0-9_]+", p.ID)
	case p.ID != dirName:
		errs.add(at, "id %q differs from the directory name %q", p.ID, dirName)
	}
	if strings.TrimSpace(p.Name) == "" {
		errs.add(at, "name is missing")
	}
	switch {
	case p.Format <= 0:
		errs.add(at, "format is missing")
	case p.Format > Format:
		errs.add(at, "format %d is newer than this game reads (%d)", p.Format, Format)
	}
	for _, list := range [][]string{p.Depends, p.Conflicts} {
		for _, id := range list {
			if !idPattern.MatchString(id) {
				errs.add(at, "pack id %q must match [a-z0-9_]+", id)
			}
		}
	}
	return errs.err()
}

// unwrapYAML drops yaml.v3's "yaml: unmarshal errors:\n  line N:" prefix
// (the position is reported separately).
func unwrapYAML(err error) string {
	var te *yaml.TypeError
	if errors.As(err, &te) && len(te.Errors) > 0 {
		s := te.Errors[0]
		if i := strings.Index(s, ": "); strings.HasPrefix(s, "line ") && i > 0 {
			s = s[i+2:]
		}
		return s
	}
	return err.Error()
}

// Select returns the enabled packs in their list order, or every problem
// of the set: an unknown or broken pack, a pack listed twice, a missing or
// later dependency, a conflict.
func Select(found []*Pack, ids []string) ([]*Pack, error) {
	byID := map[string]*Pack{}
	for _, p := range found {
		byID[p.ID] = p
	}
	var errs Errors
	var out []*Pack
	index := map[string]int{}
	for i, id := range ids {
		p, ok := byID[id]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("pack %q is not installed", id))
			continue
		case p.Err != nil:
			errs = append(errs, p.Err)
			continue
		}
		if _, dup := index[id]; dup {
			errs = append(errs, fmt.Errorf("pack %q is enabled twice", id))
			continue
		}
		index[id] = i
		out = append(out, p)
	}
	for _, p := range out {
		for _, dep := range p.Depends {
			if j, ok := index[dep]; !ok {
				errs = append(errs, fmt.Errorf("pack %q needs %q", p.ID, dep))
			} else if j > index[p.ID] {
				errs = append(errs, fmt.Errorf("pack %q needs %q enabled before it", p.ID, dep))
			}
		}
		for _, c := range p.Conflicts {
			if _, ok := index[c]; ok {
				errs = append(errs, fmt.Errorf("pack %q conflicts with %q", p.ID, c))
			}
		}
	}
	if err := errs.err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Refs are the packs' ids and versions.
func Refs(packs []*Pack) []Ref {
	out := make([]Ref, len(packs))
	for i, p := range packs {
		out[i] = Ref{p.ID, p.Version}
	}
	return out
}

// contentFiles are the pack's files of one kind, in lexical path
// order. sub is a directory ("objects") or "" for a single base name.
func (p *Pack) contentFiles(sub, base string) (paths, rels []string, err error) {
	if sub == "" {
		var found []string
		for _, ext := range []string{".yaml", ".yml", ".json"} {
			if st, e := os.Stat(filepath.Join(p.Dir, base+ext)); e == nil && !st.IsDir() {
				found = append(found, base+ext)
			}
		}
		if len(found) > 1 {
			return nil, nil, fmt.Errorf("%s: %s given twice (%s)", p.ID, base, strings.Join(found, ", "))
		}
		for _, f := range found {
			paths, rels = append(paths, filepath.Join(p.Dir, f)), append(rels, p.ID+"/"+f)
		}
		return paths, rels, nil
	}
	ents, e := os.ReadDir(filepath.Join(p.Dir, sub))
	if e != nil {
		if os.IsNotExist(e) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("%s/%s: %w", p.ID, sub, e)
	}
	var names []string
	for _, ent := range ents {
		ext := strings.ToLower(filepath.Ext(ent.Name()))
		if !ent.IsDir() && slices.Contains([]string{".yaml", ".yml", ".json"}, ext) {
			names = append(names, ent.Name())
		}
	}
	sort.Strings(names)
	for _, n := range names {
		paths = append(paths, filepath.Join(p.Dir, sub, n))
		rels = append(rels, p.ID+"/"+sub+"/"+n)
	}
	return paths, rels, nil
}
