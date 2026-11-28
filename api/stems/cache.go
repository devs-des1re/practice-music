package stems

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"practice-music/api/persist"
)

var Names = []string{"drums", "bass", "other", "vocals", "guitar", "piano"}

const (
	OffDB         = -60.0
	MaxDB         = 12.0
	manifestName  = "stems.json"
	mixName       = "mix.json"
	partSuffix    = ".part"
	wavHeaderSize = 44
)

type Source struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
}

type Manifest struct {
	Source Source `json:"source"`
	Model  string `json:"model"`
	Frames int64  `json:"frames"`
}

type Channel struct {
	DB   float64 `json:"db"`
	Mute bool    `json:"mute"`
	Solo bool    `json:"solo"`
}

type Cache struct {
	Root  string
	Model string
}

func Describe(path string) (Source, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Source{}, err
	}
	return Source{Path: path, Size: info.Size(), Modified: info.ModTime().UnixMilli()}, nil
}

func (c Cache) Folder(path string) string {
	name := filepath.Clean(path)
	if runtime.GOOS == "windows" {
		name = strings.ToLower(name)
	}
	sum := sha256.Sum256([]byte(name))
	return filepath.Join(c.Root, hex.EncodeToString(sum[:12]))
}

func (c Cache) Working(path string) string {
	return c.Folder(path) + partSuffix
}

func complete(folder string, frames int64) bool {
	for _, name := range Names {
		info, err := os.Stat(filepath.Join(folder, name+".wav"))
		if err != nil || info.Size() != wavHeaderSize+frames*4 {
			return false
		}
	}
	return true
}

func (c Cache) Ready(path string) (string, bool) {
	folder := c.Folder(path)
	var manifest Manifest
	found, err := persist.Load(filepath.Join(folder, manifestName), &manifest)
	if err != nil || !found || manifest.Model != c.Model || manifest.Frames <= 0 {
		return "", false
	}
	now, err := Describe(path)
	if err != nil || now.Size != manifest.Source.Size || now.Modified != manifest.Source.Modified {
		return "", false
	}
	return folder, complete(folder, manifest.Frames)
}

func (c Cache) Commit(before Source, frames int64) error {
	working := c.Working(before.Path)
	if !complete(working, frames) {
		return errors.New("the separated instruments are incomplete")
	}
	manifest := Manifest{Source: before, Model: c.Model, Frames: frames}
	if err := persist.Save(filepath.Join(working, manifestName), manifest); err != nil {
		return err
	}
	folder := c.Folder(before.Path)
	mix, hadMix := c.savedMix(before.Path)
	if err := os.RemoveAll(folder); err != nil {
		return err
	}
	if err := os.Rename(working, folder); err != nil {
		return err
	}
	if hadMix {
		return c.SaveMix(before.Path, mix)
	}
	return nil
}

func (c Cache) Discard(path string) {
	_ = os.RemoveAll(c.Working(path))
}

func (c Cache) Remove(path string) error {
	c.Discard(path)
	return os.RemoveAll(c.Folder(path))
}

func (c Cache) Sweep() {
	found, err := filepath.Glob(filepath.Join(c.Root, "*"+partSuffix))
	if err != nil {
		return
	}
	for _, folder := range found {
		_ = os.RemoveAll(folder)
	}
}

func FlatMix() []Channel {
	return make([]Channel, len(Names))
}

func CleanMix(mix []Channel) []Channel {
	out := FlatMix()
	for i := range out {
		if i >= len(mix) {
			break
		}
		out[i] = mix[i]
		if math.IsNaN(out[i].DB) || math.IsInf(out[i].DB, 0) {
			out[i].DB = 0
		}
		out[i].DB = math.Min(MaxDB, math.Max(OffDB, out[i].DB))
	}
	return out
}

func (c Cache) savedMix(path string) ([]Channel, bool) {
	var mix []Channel
	found, err := persist.Load(filepath.Join(c.Folder(path), mixName), &mix)
	if err != nil || !found {
		return FlatMix(), false
	}
	return CleanMix(mix), true
}

func (c Cache) Mix(path string) []Channel {
	mix, _ := c.savedMix(path)
	return mix
}

func (c Cache) SaveMix(path string, mix []Channel) error {
	return persist.Save(filepath.Join(c.Folder(path), mixName), CleanMix(mix))
}
