package assets

import (
	"bytes"
	"fmt"
)

// TextTable is a .tdb keyed string table. Text keeps the original single-byte
// encoding; the terminating NUL is not included.
type TextTable struct {
	strings map[uint32]string
}

// LoadTextTable parses id/length/payload records until EOF, as the original
// does. IDs index the table directly and need not be contiguous.
func LoadTextTable(path string) (*TextTable, error) {
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	t := &TextTable{strings: make(map[uint32]string)}
	for off := 0; off < len(b); {
		if off+8 > len(b) {
			return nil, fmt.Errorf("%s: truncated record head at %#x", path, off)
		}
		id, _ := u32(b, off)
		n, _ := u32(b, off+4)
		off += 8
		if n == 0 || uint64(n) > uint64(len(b)-off) {
			return nil, fmt.Errorf("%s: string %d length %d out of range", path, id, n)
		}
		payload := b[off : off+int(n)]
		if i := bytes.IndexByte(payload, 0); i >= 0 {
			payload = payload[:i]
		}
		t.strings[id] = string(payload)
		off += int(n)
	}
	return t, nil
}

// Text returns a label by its original numeric id.
func (t *TextTable) Text(id uint32) (string, bool) {
	if t == nil {
		return "", false
	}
	s, ok := t.strings[id]
	return s, ok
}

// With is a copy of the table with the given strings set; the receiver is
// unchanged.
func (t *TextTable) With(over map[uint32]string) *TextTable {
	c := &TextTable{strings: make(map[uint32]string)}
	if t != nil {
		for id, s := range t.strings {
			c.strings[id] = s
		}
	}
	for id, s := range over {
		c.strings[id] = s
	}
	return c
}

// Len is the number of records, including an empty id-0 record when present.
func (t *TextTable) Len() int {
	if t == nil {
		return 0
	}
	return len(t.strings)
}
