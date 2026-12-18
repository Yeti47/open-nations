package pack

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

// pos is a place in a pack file, for errors.
type pos struct {
	file string // pack id / relative path
	line int
}

func (p pos) String() string {
	if p.line > 0 {
		return fmt.Sprintf("%s:%d", p.file, p.line)
	}
	return p.file
}

// Errors is every problem found in a pack set; the set is refused while
// it is not empty.
type Errors []error

func (e Errors) Error() string {
	s := make([]string, len(e))
	for i, err := range e {
		s[i] = err.Error()
	}
	return strings.Join(s, "\n")
}

func (e *Errors) add(p pos, format string, args ...any) {
	*e = append(*e, fmt.Errorf("%s: %s", p, fmt.Sprintf(format, args...)))
}

// err is nil for an empty list.
func (e Errors) err() error {
	if len(e) == 0 {
		return nil
	}
	return e
}

// doc is one parsed file.
type doc struct {
	file string
	root *yaml.Node // nil for an empty file
}

func (d doc) at(n *yaml.Node) pos { return pos{d.file, n.Line} }

// parseFile reads one YAML (or JSON) document.
func parseFile(path, rel string) (doc, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return doc{}, fmt.Errorf("%s: %w", rel, err)
	}
	d := doc{file: rel}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	var n yaml.Node
	if err := dec.Decode(&n); err != nil {
		if errors.Is(err, io.EOF) {
			return d, nil
		}
		return d, fmt.Errorf("%s: %v", rel, err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		line := extra.Line
		if err != nil {
			return d, fmt.Errorf("%s: %v", rel, err)
		}
		return d, fmt.Errorf("%s:%d: a file holds one document", rel, line)
	}
	if len(n.Content) > 0 {
		d.root = n.Content[0]
	}
	return d, nil
}

// deref follows aliases to their anchored node.
func deref(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

// pair is one mapping entry.
type pair struct{ key, val *yaml.Node }

// pairs are a mapping's entries in file order with merge keys ("<<")
// expanded: merged entries first, an explicit key replaces a merged one.
// A key given twice explicitly is an error.
func (d doc) pairs(n *yaml.Node, errs *Errors) []pair {
	n = deref(n)
	if n == nil || n.Kind != yaml.MappingNode {
		if n != nil {
			errs.add(d.at(n), "expected a mapping")
		}
		return nil
	}
	var merged, own []pair
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := deref(n.Content[i]), n.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.Value == "<<" && k.ShortTag() == "!!merge" {
			v = deref(v)
			srcs := []*yaml.Node{v}
			if v.Kind == yaml.SequenceNode {
				srcs = v.Content
			}
			for _, s := range srcs {
				merged = append(merged, d.pairs(s, errs)...)
			}
			continue
		}
		if k.Kind == yaml.ScalarNode {
			if seen[k.Value] {
				errs.add(d.at(k), "key %q given twice", k.Value)
				continue
			}
			seen[k.Value] = true
		}
		own = append(own, pair{k, v})
	}
	out := make([]pair, 0, len(merged)+len(own))
	for _, p := range merged {
		if p.key.Kind != yaml.ScalarNode || !seen[p.key.Value] {
			out = append(out, p)
		}
	}
	return append(out, own...)
}

// fields walks a mapping whose keys are field names; an unknown key is an
// error (KnownFields).
func (d doc) fields(n *yaml.Node, errs *Errors, known map[string]bool, fn func(key string, k, v *yaml.Node)) {
	for _, p := range d.pairs(n, errs) {
		if p.key.Kind != yaml.ScalarNode {
			errs.add(d.at(p.key), "expected a field name")
			continue
		}
		if !known[p.key.Value] {
			errs.add(d.at(p.key), "unknown key %q", p.key.Value)
			continue
		}
		fn(p.key.Value, p.key, deref(p.val))
	}
}

// integer decodes a scalar integer.
func (d doc) integer(n *yaml.Node, errs *Errors) (int64, bool) {
	n = deref(n)
	var v int64
	if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!int" {
		errs.add(d.at(n), "expected an integer, got %q", nodeText(n))
		return 0, false
	}
	if err := n.Decode(&v); err != nil {
		errs.add(d.at(n), "expected an integer: %v", err)
		return 0, false
	}
	return v, true
}

// ints decodes a sequence of exactly count integers.
func (d doc) ints(n *yaml.Node, count int, errs *Errors) ([]int64, bool) {
	n = deref(n)
	if n.Kind != yaml.SequenceNode || len(n.Content) != count {
		errs.add(d.at(n), "expected a list of %d integers", count)
		return nil, false
	}
	out := make([]int64, count)
	for i, c := range n.Content {
		v, ok := d.integer(c, errs)
		if !ok {
			return nil, false
		}
		out[i] = v
	}
	return out, true
}

// str decodes a scalar as text (the target type decides: `no` is "no").
func (d doc) str(n *yaml.Node, errs *Errors) (string, bool) {
	n = deref(n)
	if n.Kind != yaml.ScalarNode || n.ShortTag() == "!!null" {
		errs.add(d.at(n), "expected text")
		return "", false
	}
	return n.Value, true
}

func nodeText(n *yaml.Node) string {
	switch n.Kind {
	case yaml.ScalarNode:
		return n.Value
	case yaml.MappingNode:
		return "a mapping"
	case yaml.SequenceNode:
		return "a list"
	}
	return "?"
}
