package engine

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"

	"github.com/Yeti47/open-nations/internal/assets"
)

// SimArtDigest hashes the art data the simulation decides on: the dv.od
// animation tables of the non-unit layers (resources, animals, props: the
// growth and yield stages of sim.World's SetFrames), each set and facing's
// presence, frame count and frame rate. dv.gd and dv.od differ between the
// language installs, so assets.GameplayDigest leaves them out; a network
// game's peers must agree on this part ("hello").
//
// The faction unit layers 0..2 are left out: their sets and frame counts
// (HasAnimSet, WalkFrames) reach only view fields (the drawn frame +0x1E4,
// the display set +0xE0), which no simulation decision reads and
// StateHash clears. The English and German installs differ there (28
// Amazon entries: the Policewoman's work set, idle frame counts).
func SimArtDigest(dataDir string) (string, error) {
	od, err := assets.LoadDVOD(firstExisting(dataDir+"/dv.OD", dataDir+"/dv.od"))
	if err != nil {
		return "", err
	}
	gd, err := assets.LoadGD(dataDir + "/dv.gd")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	var buf []byte
	for _, k := range od.AnimKeys() {
		if k[0] <= 2 {
			continue // faction unit layers: view fields only
		}
		buf = binary.LittleEndian.AppendUint32(buf[:0], uint32(k[0]))
		buf = binary.LittleEndian.AppendUint32(buf, uint32(k[1]))
		for set := 0; set < assets.AnimSets; set++ {
			for facing := 0; facing < 8; facing++ {
				name, fps, ok := od.Anim(k[0], k[1], set, facing)
				frames := -1
				if ok {
					if e, found := gd.Find(name); found {
						frames = e.FrameCount()
					}
				}
				buf = binary.LittleEndian.AppendUint32(buf, uint32(int32(frames)))
				buf = binary.LittleEndian.AppendUint32(buf, uint32(int32(fps)))
			}
		}
		h.Write(buf)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
