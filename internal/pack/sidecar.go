package pack

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// SidecarFormat is the sidecar's version.
const SidecarFormat = 1

// Sidecar is SAVEGAME.NNN.packs.json: the pack set a save was written
// with. The save itself stays in the original format. It records the packs
// and the digest; with new records also the custom id map and the
// custom-slot data the save's fixed arrays cannot hold.
type Sidecar struct {
	Format int    `json:"format"`
	Packs  []Ref  `json:"packs"`
	Digest string `json:"digest"`
	// IDs are the custom id map at save time, nil without new
	// records.
	IDs *IDs `json:"ids,omitempty"`
	Extension
}

// SidecarPath is the sidecar of a save file.
func SidecarPath(save string) string { return save + ".packs.json" }

// WriteSidecar writes the sidecar of save for r, or removes a stale one
// when the digest is empty (a vanilla save over a modded slot must not
// keep the old pack set).
//
// ext is the save's custom-slot data (CaptureExtension), nil for none.
func WriteSidecar(save string, r *Result, ext *Extension) error {
	path := SidecarPath(save)
	if r == nil || r.Digest == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	sc := Sidecar{Format: SidecarFormat, Packs: r.Packs, Digest: r.Digest}
	if !r.IDs.Empty() {
		sc.IDs = r.IDs
	}
	if ext != nil {
		sc.Extension = *ext
	}
	b, err := json.MarshalIndent(sc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// ReadSidecar reads the sidecar of save; a save without one has the empty
// digest.
func ReadSidecar(save string) (Sidecar, error) {
	b, err := os.ReadFile(SidecarPath(save))
	if errors.Is(err, os.ErrNotExist) {
		return Sidecar{Format: SidecarFormat}, nil
	}
	if err != nil {
		return Sidecar{}, err
	}
	var s Sidecar
	if err := json.Unmarshal(b, &s); err != nil {
		return Sidecar{}, fmt.Errorf("%s: %w", SidecarPath(save), err)
	}
	if s.Format > SidecarFormat {
		return Sidecar{}, fmt.Errorf("%s: format %d is newer than this game reads (%d)", SidecarPath(save), s.Format, SidecarFormat)
	}
	return s, nil
}

// MismatchError refuses a save whose pack set differs from the enabled
// one.
type MismatchError struct {
	Needs []Ref // the save's packs ("" digest: none)
}

func (e *MismatchError) Error() string {
	if len(e.Needs) == 0 {
		return "the save was written without content packs; disable them to load it"
	}
	s := make([]string, len(e.Needs))
	for i, r := range e.Needs {
		s[i] = r.String()
	}
	return "the save needs the content packs " + strings.Join(s, ", ")
}

// CheckSave refuses save unless the enabled packs give exactly its
// recorded digest, and returns its custom-slot data.
func CheckSave(save, digest string) (*Extension, error) {
	s, err := ReadSidecar(save)
	if err != nil {
		return nil, err
	}
	if s.Digest != digest {
		if s.Digest == "" {
			return nil, &MismatchError{}
		}
		return nil, &MismatchError{Needs: s.Packs}
	}
	if s.Extension.Empty() {
		return nil, nil
	}
	return &s.Extension, nil
}

// RemoveSidecar deletes the sidecar of a deleted save (a missing one is
// fine).
func RemoveSidecar(save string) error {
	if err := os.Remove(SidecarPath(save)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
