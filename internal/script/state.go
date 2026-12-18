package script

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.starlark.net/starlark"
)

// The script state: per pack its store and generator, as canonical JSON,
// the same bytes for the same state on every peer:
//
//	{"<pack>":{"rand":"<state hex>:<inc hex>","store":{...}}...}
//
// packs and dict keys sorted, ints without and floats with a '.' or an
// exponent, so a reload gives back the same types.

// maxDepth bounds nested lists and dicts in the store.
const maxDepth = 32

// State implements sim.ScriptHost.
func (h *Host) State() []byte {
	b := []byte{'{'}
	for i, id := range sortedKeys(h.stores) {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendQuote(b, id) // pack ids are [a-z0-9_]+
		b = append(b, `:{"rand":`...)
		r := h.rngs[id]
		b = strconv.AppendQuote(b, fmt.Sprintf("%016x:%016x", r.state, r.inc))
		b = append(b, `,"store":`...)
		var err error
		if b, err = encodeValue(b, h.stores[id], 0); err != nil {
			// checkStore keeps the store encodable; an error here is a bug.
			panic(fmt.Sprintf("script %s: store: %v", id, err))
		}
		b = append(b, '}')
	}
	return append(b, '}')
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// encodeValue appends v's canonical JSON, or refuses a value a store may
// not hold.
func encodeValue(b []byte, v starlark.Value, depth int) ([]byte, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("nested deeper than %d", maxDepth)
	}
	switch x := v.(type) {
	case starlark.NoneType:
		return append(b, "null"...), nil
	case starlark.Bool:
		return strconv.AppendBool(b, bool(x)), nil
	case starlark.Int:
		n, ok := x.Int64()
		if !ok {
			return nil, fmt.Errorf("int %s is outside int64", x)
		}
		return strconv.AppendInt(b, n, 10), nil
	case starlark.Float:
		f := float64(x)
		if math.IsInf(f, 0) || math.IsNaN(f) {
			return nil, fmt.Errorf("float %v is not finite", f)
		}
		s := strconv.FormatFloat(f, 'g', -1, 64)
		if !strings.ContainsAny(s, ".eE") {
			s += ".0"
		}
		return append(b, s...), nil
	case starlark.String:
		if !utf8.ValidString(string(x)) {
			return nil, fmt.Errorf("string is not UTF-8")
		}
		j, _ := json.Marshal(string(x))
		return append(b, j...), nil
	case *starlark.List, starlark.Tuple:
		it := v.(starlark.Indexable)
		b = append(b, '[')
		for i := 0; i < it.Len(); i++ {
			if i > 0 {
				b = append(b, ',')
			}
			var err error
			if b, err = encodeValue(b, it.Index(i), depth+1); err != nil {
				return nil, err
			}
		}
		return append(b, ']'), nil
	case *starlark.Dict:
		keys := make([]string, 0, x.Len())
		for _, k := range x.Keys() {
			s, ok := k.(starlark.String)
			if !ok {
				return nil, fmt.Errorf("dict key %s is not a string", k)
			}
			if !utf8.ValidString(string(s)) {
				return nil, fmt.Errorf("dict key is not UTF-8")
			}
			keys = append(keys, string(s))
		}
		sort.Strings(keys)
		b = append(b, '{')
		for i, k := range keys {
			if i > 0 {
				b = append(b, ',')
			}
			j, _ := json.Marshal(k)
			b = append(append(b, j...), ':')
			val, _, _ := x.Get(starlark.String(k))
			var err error
			if b, err = encodeValue(b, val, depth+1); err != nil {
				return nil, err
			}
		}
		return append(b, '}'), nil
	}
	return nil, fmt.Errorf("%s values cannot be stored", v.Type())
}

// load restores a State.
func (h *Host) load(state []byte) error {
	d := json.NewDecoder(bytes.NewReader(state))
	d.UseNumber()
	var raw map[string]struct {
		Rand  string          `json:"rand"`
		Store json.RawMessage `json:"store"`
	}
	if err := d.Decode(&raw); err != nil {
		return err
	}
	for _, id := range h.prog.packs {
		p, ok := raw[id]
		if !ok {
			return fmt.Errorf("no state for pack %s", id)
		}
		var s, inc uint64
		if _, err := fmt.Sscanf(p.Rand, "%016x:%016x", &s, &inc); err != nil {
			return fmt.Errorf("%s: rand: %w", id, err)
		}
		h.rngs[id] = &pcg{state: s, inc: inc}
		v, err := decodeJSON(p.Store)
		if err != nil {
			return fmt.Errorf("%s: store: %w", id, err)
		}
		dict, ok := v.(*starlark.Dict)
		if !ok {
			return fmt.Errorf("%s: store is not a dict", id)
		}
		h.stores[id] = dict
	}
	if len(raw) != len(h.prog.packs) {
		return fmt.Errorf("state for %d packs, the scripts have %d", len(raw), len(h.prog.packs))
	}
	return nil
}

func decodeJSON(b []byte) (starlark.Value, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	return toStarlark(v)
}

func toStarlark(v any) (starlark.Value, error) {
	switch x := v.(type) {
	case nil:
		return starlark.None, nil
	case bool:
		return starlark.Bool(x), nil
	case json.Number:
		s := string(x)
		if strings.ContainsAny(s, ".eE") {
			f, err := strconv.ParseFloat(s, 64)
			return starlark.Float(f), err
		}
		n, err := strconv.ParseInt(s, 10, 64)
		return starlark.MakeInt64(n), err
	case string:
		return starlark.String(x), nil
	case []any:
		out := make([]starlark.Value, len(x))
		for i, e := range x {
			var err error
			if out[i], err = toStarlark(e); err != nil {
				return nil, err
			}
		}
		return starlark.NewList(out), nil
	case map[string]any:
		d := starlark.NewDict(len(x))
		for _, k := range sortedKeys(x) {
			e, err := toStarlark(x[k])
			if err != nil {
				return nil, err
			}
			_ = d.SetKey(starlark.String(k), e)
		}
		return d, nil
	}
	return nil, fmt.Errorf("unexpected %T", v)
}

// pcg is PCG-XSH-RR 64/32 (O'Neill), the packs' generator: integer
// arithmetic only, so it is the same on every architecture.
type pcg struct{ state, inc uint64 }

func newPCG(seed, seq uint64) *pcg {
	p := &pcg{inc: seq<<1 | 1}
	p.next()
	p.state += seed
	p.next()
	return p
}

func (p *pcg) next() uint32 {
	old := p.state
	p.state = old*6364136223846793005 + p.inc
	xs := uint32(((old >> 18) ^ old) >> 27)
	rot := uint32(old >> 59)
	return xs>>rot | xs<<((-rot)&31)
}

// below is uniform in [0, n) by rejection, n in 1..2^32-1.
func (p *pcg) below(n uint32) uint32 {
	threshold := -n % n
	for {
		if r := p.next(); r >= threshold {
			return r % n
		}
	}
}
