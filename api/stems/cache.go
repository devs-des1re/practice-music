package stems

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"practice-music/api/persist"
)

var Names = []string{"drums", "bass", "other", "vocals", "guitar", "piano"}

var KitNames = []string{"kick", "snare", "toms", "hh", "ride", "crash", "kitrest"}

const (
	OffDB         = -60.0
	MaxDB         = 12.0
	MaxParts      = 16
	DrumsPart     = "drums"
	RestPart      = "kitrest"
	manifestName  = "stems.json"
	mixName       = "mix.json"
	partSuffix    = ".part"
	wavHeaderSize = 44
	renameTries   = 20
	renamePause   = 150 * time.Millisecond
)

type Source struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
}

type Manifest struct {
	Source Source   `json:"source"`
	Model  string   `json:"model"`
	Frames int64    `json:"frames"`
	Parts  []string `json:"parts,omitempty"`
}

type Entry struct {
	Folder string
	Model  string
	Frames int64
	Parts  []string
}

type Channel struct {
	DB   float64 `json:"db"`
	Mute bool    `json:"mute"`
	Solo bool    `json:"solo"`
}

type Cache struct {
	Root string
}

func ValidPart(name string) bool {
	return slices.Contains(Names, name) || slices.Contains(KitNames, name)
}

func ValidParts(parts []string) bool {
	if len(parts) == 0 || len(parts) > MaxParts {
		return false
	}
	for i, name := range parts {
		if !ValidPart(name) || slices.Contains(parts[:i], name) {
			return false
		}
	}
	return true
}

func HasKit(parts []string) bool {
	for _, name := range KitNames {
		if !slices.Contains(parts, name) {
			return false
		}
	}
	return true
}

func Playable(parts []string) []string {
	if !HasKit(parts) {
		return slices.Clone(parts)
	}
	return slices.DeleteFunc(slices.Clone(parts), func(name string) bool { return name == DrumsPart })
}

func Describe(path string) (Source, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Source{}, err
	}
	return Source{Path: path, Size: info.Size(), Modified: info.ModTime().UnixMilli()}, nil
}

func FolderName(path string) string {
	name := filepath.Clean(path)
	if runtime.GOOS == "windows" {
		name = strings.ToLower(name)
	}
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:12])
}

func (c Cache) Folder(path string) string {
	return filepath.Join(c.Root, FolderName(path))
}

func (c Cache) Working(path string) string {
	return c.Folder(path) + partSuffix
}

func PartPath(folder, name string) string {
	return filepath.Join(folder, name+".wav")
}

func complete(folder string, frames int64, parts []string) bool {
	for _, name := range parts {
		info, err := os.Stat(PartPath(folder, name))
		if err != nil || info.Size() != wavHeaderSize+frames*4 {
			return false
		}
	}
	return true
}

func (c Cache) Entry(path string) (Entry, bool) {
	folder := c.Folder(path)
	var manifest Manifest
	found, err := persist.Load(filepath.Join(folder, manifestName), &manifest)
	if err != nil || !found || manifest.Model == "" || manifest.Frames <= 0 {
		return Entry{}, false
	}
	if len(manifest.Parts) == 0 {
		manifest.Parts = slices.Clone(Names)
	}
	if !ValidParts(manifest.Parts) {
		return Entry{}, false
	}
	now, err := Describe(path)
	if err != nil || now.Size != manifest.Source.Size || now.Modified != manifest.Source.Modified {
		return Entry{}, false
	}
	if !complete(folder, manifest.Frames, manifest.Parts) {
		return Entry{}, false
	}
	return Entry{Folder: folder, Model: manifest.Model, Frames: manifest.Frames, Parts: manifest.Parts}, true
}

func renameWhenFree(from, to string) error {
	var err error
	for range renameTries {
		if err = os.Rename(from, to); err == nil || !errors.Is(err, fs.ErrPermission) {
			return err
		}
		time.Sleep(renamePause)
	}
	return err
}

func (c Cache) Commit(before Source, frames int64, parts []string, model string) error {
	if !ValidParts(parts) || model == "" {
		return errors.New("the separation did not say what it made")
	}
	working := c.Working(before.Path)
	if !complete(working, frames, parts) {
		return errors.New("the separated instruments are incomplete")
	}
	manifest := Manifest{Source: before, Model: model, Frames: frames, Parts: parts}
	if err := persist.Save(filepath.Join(working, manifestName), manifest); err != nil {
		return err
	}
	folder := c.Folder(before.Path)
	saved := c.savedMix(before.Path)
	old := folder + ".old"
	_ = os.RemoveAll(old)
	had := false
	if _, err := os.Stat(folder); err == nil {
		if err := renameWhenFree(folder, old); err != nil {
			return fmt.Errorf("the previous instruments are in use: %w", err)
		}
		had = true
	}
	if err := renameWhenFree(working, folder); err != nil {
		if had {
			_ = os.Rename(old, folder)
		}
		return err
	}
	_ = os.RemoveAll(old)
	if len(saved) > 0 {
		return persist.Save(filepath.Join(folder, mixName), saved)
	}
	return nil
}

func linkOrCopy(from, to string) error {
	if os.Link(from, to) == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

func (c Cache) Seed(path string, parts []string) error {
	working := c.Working(path)
	if err := os.RemoveAll(working); err != nil {
		return err
	}
	if err := os.MkdirAll(working, 0o755); err != nil {
		return err
	}
	for _, name := range parts {
		if err := linkOrCopy(PartPath(c.Folder(path), name), PartPath(working, name)); err != nil {
			return fmt.Errorf("could not reuse the %s part: %w", name, err)
		}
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
	for _, pattern := range []string{"*" + partSuffix, "*.old"} {
		found, err := filepath.Glob(filepath.Join(c.Root, pattern))
		if err != nil {
			continue
		}
		for _, folder := range found {
			_ = os.RemoveAll(folder)
		}
	}
}

func FlatMix(count int) []Channel {
	return make([]Channel, count)
}

func CleanChannel(c Channel) Channel {
	if math.IsNaN(c.DB) || math.IsInf(c.DB, 0) {
		c.DB = 0
	}
	c.DB = math.Min(MaxDB, math.Max(OffDB, c.DB))
	return c
}

func CleanMix(mix []Channel, count int) []Channel {
	out := FlatMix(count)
	for i := range out {
		if i < len(mix) {
			out[i] = CleanChannel(mix[i])
		}
	}
	return out
}

func (c Cache) savedMix(path string) map[string]Channel {
	out := map[string]Channel{}
	data, err := os.ReadFile(filepath.Join(c.Folder(path), mixName))
	if err != nil {
		return out
	}
	var named map[string]Channel
	if json.Unmarshal(data, &named) == nil {
		for name, channel := range named {
			if ValidPart(name) {
				out[name] = CleanChannel(channel)
			}
		}
		return out
	}
	var ordered []Channel
	if json.Unmarshal(data, &ordered) == nil {
		for i, channel := range ordered {
			if i < len(Names) {
				out[Names[i]] = CleanChannel(channel)
			}
		}
	}
	return out
}

func (c Cache) Mix(path string, parts []string) []Channel {
	saved := c.savedMix(path)
	out := FlatMix(len(parts))
	for i, name := range parts {
		channel, ok := saved[name]
		if !ok && slices.Contains(KitNames, name) {
			channel = saved[DrumsPart]
		}
		out[i] = channel
	}
	return out
}

func (c Cache) SaveMix(path string, parts []string, mix []Channel) error {
	saved := c.savedMix(path)
	for i, name := range parts {
		if i < len(mix) && ValidPart(name) {
			saved[name] = CleanChannel(mix[i])
		}
	}
	return persist.Save(filepath.Join(c.Folder(path), mixName), saved)
}
