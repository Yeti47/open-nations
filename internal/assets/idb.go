package assets

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
)

const idbRecordSize = 0xD4

// InfoTable is a faction's DV.idb building/research/unit information table.
// Records are addressed by their stored id, not by file order, matching the
// original.
type InfoTable struct {
	records map[uint32]InfoRecord
}

// InfoRecord is the fixed 52-byte header and lazily-skipped 160-byte description
// of one .idb record. Prerequisite -1 means no prerequisite.
type InfoRecord struct {
	ID            uint32
	Prerequisites [3]int32
	Cost          uint32
	Name          string
	Description   string
	// Description128 is the first 0x80 bytes of the 160-byte description block,
	// NUL/space trimmed: the Research and History panels call ReadFile(...,
	// 0x80) from the stored +0x38 file offset.
	Description128 string
	// Custom marks a content pack's new research (ids >= 256); Tech is
	// the lowest mission tech level that starts it researched, -1 never.
	Custom bool
	Tech   int32
}

// LoadInfoTable parses all 212-byte records in a DV.idb file.
func LoadInfoTable(path string) (*InfoTable, error) {
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	if len(b)%idbRecordSize != 0 {
		return nil, fmt.Errorf("%s: size %d is not a multiple of %d", path, len(b), idbRecordSize)
	}
	t := &InfoTable{records: make(map[uint32]InfoRecord, len(b)/idbRecordSize)}
	for off := 0; off < len(b); off += idbRecordSize {
		id, _ := u32(b, off)
		r := InfoRecord{ID: id, Cost: u32At(b, off+0x10)}
		for i := range r.Prerequisites {
			r.Prerequisites[i] = int32(u32At(b, off+4+i*4))
		}
		r.Name = fixedString(b[off+0x14 : off+0x34])
		r.Description = fixedString(b[off+0x34 : off+0xD4])
		r.Description128 = fixedString(b[off+0x34 : off+0x34+0x80])
		t.records[id] = r
	}
	return t, nil
}

// NewInfoTable builds a table from records keyed by their ID, for callers
// that synthesize research state (tests, tools).
func NewInfoTable(records []InfoRecord) *InfoTable {
	t := &InfoTable{records: make(map[uint32]InfoRecord, len(records))}
	for _, r := range records {
		t.records[r.ID] = r
	}
	return t
}

// At returns the information record with the given id.
func (t *InfoTable) At(id uint32) (InfoRecord, bool) {
	if t == nil {
		return InfoRecord{}, false
	}
	r, ok := t.records[id]
	return r, ok
}

// Records returns the records in ascending id order.
func (t *InfoTable) Records() []InfoRecord {
	if t == nil {
		return nil
	}
	out := make([]InfoRecord, 0, len(t.records))
	for _, r := range t.records {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Len is the number of records in the table.
func (t *InfoTable) Len() int {
	if t == nil {
		return 0
	}
	return len(t.records)
}

func fixedString(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimRight(string(b), " ")
}
