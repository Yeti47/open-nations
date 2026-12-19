package lobby

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/Yeti47/open-nations/internal/netproto"
)

// A stored save (B.11): one file per save, the magic, a u32 header
// length, the JSON header and the deflated snapshot as the donor uploaded
// it.
const (
	saveExt     = ".onsave"
	saveVersion = 1
	// maxHeader bounds a save file's JSON header.
	maxHeader = 64 << 10
)

var saveMagic = [4]byte{'O', 'N', 'M', 'S'}

// saveIDPattern is what a save id may look like: a random hex id, or an
// autosave's "auto-" and its game's hex id. Ids name files, so nothing
// else is accepted.
var saveIDPattern = regexp.MustCompile(`^(auto-)?[0-9a-f]{8,32}$`)

// errStoreFull refuses a named save when no autosave is left to evict.
var errStoreFull = errors.New("lobby: the save store is full")

// saveHeader is a save file's header.
type saveHeader struct {
	Version   int              `json:"version"`
	ID        string           `json:"id"`
	Game      string           `json:"game"`
	Name      string           `json:"name"`
	Auto      bool             `json:"auto,omitempty"`
	Created   int64            `json:"created"`
	Lobby     string           `json:"lobby"`
	Options   netproto.Options `json:"options"`
	Build     string           `json:"build"`
	Digest    string           `json:"digest"`
	Packs     []string         `json:"packs,omitempty"`
	Reference int              `json:"reference"`
	Turn      uint32           `json:"turn"`
	TurnTicks int              `json:"turn_ticks"`
	Delay     int              `json:"delay"`
	Humans    []netproto.Human `json:"humans"`
}

func (h saveHeader) info() netproto.SaveInfo {
	return netproto.SaveInfo{ID: h.ID, Name: h.Name, Lobby: h.Lobby, Created: h.Created, Turn: h.Turn,
		Auto: h.Auto, Humans: h.Humans, Options: h.Options}
}

// store is the save directory and its index. It has its own lock: files
// are written outside the server's.
type store struct {
	dir string
	max int

	mu    sync.Mutex
	index map[string]saveHeader
}

// openStore indexes dir (created if missing); unreadable files are
// logged and skipped.
func openStore(dir string, max int, logf func(string, ...any)) (*store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &store{dir: dir, max: max, index: map[string]saveHeader{}}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		name := e.Name()
		id, ok := strings.CutSuffix(name, saveExt)
		if !ok || e.IsDir() {
			continue
		}
		if !saveIDPattern.MatchString(id) {
			logf("lobby: saves: skipping %s: not a save id", name)
			continue
		}
		h, err := readHeader(filepath.Join(dir, name))
		if err != nil || h.ID != id {
			logf("lobby: saves: skipping %s: %v", name, err)
			continue
		}
		s.index[id] = h
	}
	logf("lobby: saves: %d in %s", len(s.index), dir)
	return s, nil
}

func (s *store) path(id string) string { return filepath.Join(s.dir, id+saveExt) }

// list is the saves of one game data digest, newest first.
func (s *store) list(digest string) []netproto.SaveInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []netproto.SaveInfo{}
	for _, h := range s.index {
		if h.Digest == digest {
			out = append(out, h.info())
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Created != out[j].Created {
			return out[i].Created > out[j].Created
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *store) header(id string) (saveHeader, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.index[id]
	return h, ok
}

// room reports whether a save with id fits: an existing id is replaced,
// an autosave or a store with an autosave to evict always fits.
func (s *store) room(id string, auto bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.roomLocked(id, auto)
}

func (s *store) roomLocked(id string, auto bool) bool {
	if _, ok := s.index[id]; ok || len(s.index) < s.max || auto {
		return true
	}
	for _, h := range s.index {
		if h.Auto {
			return true
		}
	}
	return false
}

// put writes a save (temporary file, sync, rename) and evicts the oldest
// autosaves above the bound.
func (s *store) put(h saveHeader, data []byte) error {
	if !saveIDPattern.MatchString(h.ID) {
		return fmt.Errorf("lobby: bad save id %q", h.ID)
	}
	s.mu.Lock()
	if !s.roomLocked(h.ID, h.Auto) {
		s.mu.Unlock()
		return errStoreFull
	}
	s.mu.Unlock()
	hb, err := json.Marshal(h)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".save-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // gone after the rename
	var b bytes.Buffer
	b.Write(saveMagic[:])
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(hb)))
	b.Write(hb)
	b.Write(data)
	if _, err := tmp.Write(b.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), s.path(h.ID)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.index[h.ID] = h
	for len(s.index) > s.max {
		old := ""
		for id, e := range s.index {
			if e.Auto && id != h.ID && (old == "" || e.Created < s.index[old].Created ||
				e.Created == s.index[old].Created && id < old) {
				old = id
			}
		}
		if old == "" {
			break
		}
		_ = os.Remove(s.path(old))
		delete(s.index, old)
	}
	return nil
}

// data reads a save's snapshot.
func (s *store) data(id string) (saveHeader, []byte, error) {
	h, ok := s.header(id)
	if !ok {
		return h, nil, os.ErrNotExist
	}
	f, err := os.Open(s.path(id))
	if err != nil {
		return h, nil, err
	}
	defer f.Close()
	if _, err := readHeaderFrom(f); err != nil {
		return h, nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, netproto.MaxSnapChunks*netproto.MaxSnapChunk+1))
	if err != nil {
		return h, nil, err
	}
	if len(data) == 0 || len(data) > netproto.MaxSnapChunks*netproto.MaxSnapChunk {
		return h, nil, errors.New("lobby: save snapshot size out of range")
	}
	return h, data, nil
}

// remove deletes a save.
func (s *store) remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.index[id]; !ok {
		return false
	}
	_ = os.Remove(s.path(id))
	delete(s.index, id)
	return true
}

func readHeader(path string) (saveHeader, error) {
	f, err := os.Open(path)
	if err != nil {
		return saveHeader{}, err
	}
	defer f.Close()
	return readHeaderFrom(f)
}

func readHeaderFrom(r io.Reader) (saveHeader, error) {
	var magic [4]byte
	var n uint32
	if _, err := io.ReadFull(r, magic[:]); err != nil || magic != saveMagic {
		return saveHeader{}, errors.New("not a save file")
	}
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil || n > maxHeader {
		return saveHeader{}, errors.New("bad save header length")
	}
	hb := make([]byte, n)
	if _, err := io.ReadFull(r, hb); err != nil {
		return saveHeader{}, err
	}
	var h saveHeader
	if err := json.Unmarshal(hb, &h); err != nil {
		return saveHeader{}, err
	}
	if h.Version != saveVersion {
		return saveHeader{}, fmt.Errorf("save version %d", h.Version)
	}
	return h, nil
}
