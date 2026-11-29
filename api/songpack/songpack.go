package songpack

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"practice-music/api/library"
	"practice-music/api/refusal"
	"practice-music/api/stems"
)

const (
	Format        = "practicemusic-songpack"
	Version       = 1
	Extension     = ".pmsong"
	manifestEntry = "pack.json"
	maxSongs      = 500
	maxManifest   = 4 << 20
	maxSongBytes  = int64(4) << 30
	maxFrames     = int64(44_100 * 3600)
	maxNameRunes  = 120
	wavHeader     = 44
)

type Section struct {
	Name    string  `json:"name"`
	StartMs float64 `json:"startMs"`
	EndMs   float64 `json:"endMs"`
}

type Instruments struct {
	Model  string                   `json:"model"`
	Frames int64                    `json:"frames"`
	Parts  []string                 `json:"parts"`
	Mix    map[string]stems.Channel `json:"mix"`
}

type Song struct {
	Name        string        `json:"name"`
	Title       string        `json:"title"`
	Artist      string        `json:"artist"`
	Album       string        `json:"album"`
	Tags        []string      `json:"tags"`
	DurationMs  int64         `json:"durationMs"`
	Kind        string        `json:"kind"`
	Bytes       int64         `json:"bytes"`
	SHA256      string        `json:"sha256"`
	Grid        *library.Grid `json:"grid,omitempty"`
	Sections    []Section     `json:"sections"`
	Instruments *Instruments  `json:"instruments,omitempty"`
}

type Manifest struct {
	Format    string `json:"format"`
	Version   int    `json:"version"`
	App       string `json:"app"`
	CreatedAt string `json:"createdAt"`
	Songs     []Song `json:"songs"`
}

type Source struct {
	Song       Song
	Path       string
	PartFolder string
}

type Progress func(done, total int64, title string)

type meter struct {
	ctx    context.Context
	reader io.Reader
	done   *int64
	total  int64
	title  string
	last   time.Time
	notify Progress
}

func (m *meter) Read(p []byte) (int, error) {
	if err := m.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := m.reader.Read(p)
	*m.done += int64(n)
	if time.Since(m.last) >= 200*time.Millisecond {
		m.last = time.Now()
		m.notify(*m.done, m.total, m.title)
	}
	return n, err
}

func songEntry(index int, name string) string {
	return fmt.Sprintf("songs/%d/%s", index, name)
}

func partEntry(index int, part string) string {
	return fmt.Sprintf("songs/%d/parts/%s.wav", index, part)
}

func SafeName(name string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	ext := strings.ToLower(filepath.Ext(name))
	stem := name[:len(name)-len(filepath.Ext(name))]
	kept := []rune{}
	for _, r := range stem {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" -_()[]&',.", r) {
			kept = append(kept, r)
		}
		if len(kept) == maxNameRunes {
			break
		}
	}
	clean := strings.Trim(string(kept), " .")
	if clean == "" || reserved(clean) {
		clean = "song"
	}
	return clean + ext
}

func reserved(stem string) bool {
	upper, _, _ := strings.Cut(strings.ToUpper(stem), ".")
	switch upper {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(upper) == 4 && (strings.HasPrefix(upper, "COM") || strings.HasPrefix(upper, "LPT")) {
		return upper[3] >= '0' && upper[3] <= '9'
	}
	return false
}

func Size(sources []Source) (int64, error) {
	total := int64(0)
	for _, source := range sources {
		info, err := os.Stat(source.Path)
		if err != nil {
			return 0, fmt.Errorf("%s cannot be read: %w", source.Song.Title, err)
		}
		total += info.Size()
		if source.Song.Instruments != nil {
			total += int64(len(source.Song.Instruments.Parts)) * (wavHeader + source.Song.Instruments.Frames*4)
		}
	}
	return total, nil
}

func addFile(ctx context.Context, archive *zip.Writer, entry, file string, method uint16, state *meter) (string, int64, error) {
	handle, err := os.Open(file)
	if err != nil {
		return "", 0, err
	}
	defer handle.Close()
	writer, err := archive.CreateHeader(&zip.FileHeader{Name: entry, Method: method, Modified: time.Now()})
	if err != nil {
		return "", 0, err
	}
	sum := sha256.New()
	state.ctx, state.reader = ctx, handle
	size, err := io.Copy(io.MultiWriter(writer, sum), state)
	return hex.EncodeToString(sum.Sum(nil)), size, err
}

func Write(ctx context.Context, out io.Writer, app string, sources []Source, notify Progress) error {
	if len(sources) == 0 || len(sources) > maxSongs {
		return refusal.Errorf("a song pack holds between 1 and %d songs", maxSongs)
	}
	total, err := Size(sources)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(out)
	archive.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(w, flate.BestSpeed)
	})
	done := int64(0)
	manifest := Manifest{Format: Format, Version: Version, App: app, CreatedAt: time.Now().UTC().Format(time.RFC3339), Songs: []Song{}}
	for index, source := range sources {
		song := source.Song
		song.Name = SafeName(filepath.Base(source.Path))
		state := &meter{done: &done, total: total, title: song.Title, notify: notify}
		sum, size, err := addFile(ctx, archive, songEntry(index, song.Name), source.Path, zip.Store, state)
		if err != nil {
			return fmt.Errorf("could not add %s: %w", song.Title, err)
		}
		song.SHA256, song.Bytes = sum, size
		if song.Instruments != nil {
			for _, part := range song.Instruments.Parts {
				if _, _, err := addFile(ctx, archive, partEntry(index, part), stems.PartPath(source.PartFolder, part), zip.Deflate, state); err != nil {
					return fmt.Errorf("could not add the %s part of %s: %w", part, song.Title, err)
				}
			}
		}
		manifest.Songs = append(manifest.Songs, song)
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	writer, err := archive.Create(manifestEntry)
	if err != nil {
		return err
	}
	if _, err := writer.Write(data); err != nil {
		return err
	}
	return archive.Close()
}

type Pack struct {
	Manifest Manifest
	file     *os.File
	entries  map[string]*zip.File
}

func (p *Pack) Close() error { return p.file.Close() }

func (p *Pack) TotalBytes() int64 {
	total := int64(0)
	for _, entry := range p.entries {
		total += int64(entry.UncompressedSize64)
	}
	return total
}

func Open(file string) (*Pack, error) {
	handle, err := os.Open(file)
	if err != nil {
		return nil, refusal.New("that song pack cannot be opened")
	}
	pack, err := read(handle)
	if err != nil {
		handle.Close()
		return nil, err
	}
	return pack, nil
}

func read(handle *os.File) (*Pack, error) {
	info, err := handle.Stat()
	if err != nil {
		return nil, err
	}
	damaged := refusal.New("that file is not a PracticeMusic song pack, or it is damaged")
	archive, err := zip.NewReader(handle, info.Size())
	if err != nil {
		return nil, damaged
	}
	pack := &Pack{file: handle, entries: map[string]*zip.File{}}
	for _, entry := range archive.File {
		pack.entries[entry.Name] = entry
	}
	document := pack.entries[manifestEntry]
	if document == nil {
		return nil, damaged
	}
	reader, err := document.Open()
	if err != nil {
		return nil, damaged
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, maxManifest+1))
	if err != nil || len(data) > maxManifest || json.Unmarshal(data, &pack.Manifest) != nil || pack.Manifest.Format != Format {
		return nil, damaged
	}
	if pack.Manifest.Version > Version {
		return nil, refusal.New("that song pack was made by a newer version of PracticeMusic")
	}
	if pack.Manifest.Version < 1 || len(pack.Manifest.Songs) == 0 || len(pack.Manifest.Songs) > maxSongs {
		return nil, damaged
	}
	for index := range pack.Manifest.Songs {
		if err := pack.check(index); err != nil {
			return nil, refusal.Errorf("that song pack is damaged: %w", err)
		}
	}
	return pack, nil
}

func (p *Pack) check(index int) error {
	song := &p.Manifest.Songs[index]
	if song.Name == "" || song.Name != SafeName(song.Name) || path.Base(song.Name) != song.Name {
		return errors.New("a song has an unusable file name")
	}
	if _, ok := library.KindOf(song.Name); !ok {
		return fmt.Errorf("%s is not a song file", song.Name)
	}
	entry := p.entries[songEntry(index, song.Name)]
	if entry == nil || song.Bytes <= 0 || song.Bytes > maxSongBytes || int64(entry.UncompressedSize64) != song.Bytes || len(song.SHA256) != 64 {
		return fmt.Errorf("%s is missing or the wrong size", song.Name)
	}
	if song.Instruments == nil {
		return nil
	}
	parts := song.Instruments
	if !stems.ValidParts(parts.Parts) || parts.Model == "" || parts.Frames <= 0 || parts.Frames > maxFrames {
		return fmt.Errorf("the instruments of %s are not usable", song.Name)
	}
	for _, name := range parts.Parts {
		piece := p.entries[partEntry(index, name)]
		if piece == nil || int64(piece.UncompressedSize64) != wavHeader+parts.Frames*4 {
			return fmt.Errorf("the %s part of %s is missing or the wrong size", name, song.Name)
		}
	}
	return nil
}

func (p *Pack) copyOut(ctx context.Context, entry *zip.File, target string, limit int64, state *meter) (string, error) {
	reader, err := entry.Open()
	if err != nil {
		return "", err
	}
	defer reader.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	state.ctx, state.reader = ctx, io.LimitReader(reader, limit+1)
	written, err := io.Copy(io.MultiWriter(out, sum), state)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && written != limit {
		err = errors.New("a file in the pack is the wrong size")
	}
	if err != nil {
		_ = os.Remove(target)
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

func fileDigest(file string) (string, error) {
	handle, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer handle.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, handle); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

func numbered(name string, attempt int) string {
	if attempt == 0 {
		return name
	}
	ext := filepath.Ext(name)
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), attempt+1, ext)
}

func (p *Pack) PlaceSong(ctx context.Context, index int, folder string, done *int64, notify Progress) (string, bool, error) {
	song := p.Manifest.Songs[index]
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", false, err
	}
	for attempt := range 1000 {
		target := filepath.Join(folder, numbered(song.Name, attempt))
		info, err := os.Stat(target)
		if err == nil {
			if info.Size() == song.Bytes {
				if sum, err := fileDigest(target); err == nil && sum == song.SHA256 {
					*done += song.Bytes
					return target, false, nil
				}
			}
			continue
		}
		temporary := target + ".importing"
		_ = os.Remove(temporary)
		state := &meter{done: done, total: p.TotalBytes(), title: song.Title, notify: notify}
		sum, err := p.copyOut(ctx, p.entries[songEntry(index, song.Name)], temporary, song.Bytes, state)
		if err == nil && sum != song.SHA256 {
			err = fmt.Errorf("%s does not match the pack, so it was not added", song.Name)
		}
		if err == nil {
			err = os.Rename(temporary, target)
		}
		if err != nil {
			_ = os.Remove(temporary)
			return "", false, err
		}
		return target, true, nil
	}
	return "", false, fmt.Errorf("there are already too many files called %s", song.Name)
}

func (p *Pack) PlaceParts(ctx context.Context, index int, folder string, done *int64, notify Progress) error {
	song := p.Manifest.Songs[index]
	if song.Instruments == nil {
		return nil
	}
	if err := os.RemoveAll(folder); err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	for _, name := range song.Instruments.Parts {
		state := &meter{done: done, total: p.TotalBytes(), title: song.Title, notify: notify}
		if _, err := p.copyOut(ctx, p.entries[partEntry(index, name)], stems.PartPath(folder, name), wavHeader+song.Instruments.Frames*4, state); err != nil {
			return fmt.Errorf("the %s part could not be unpacked: %w", name, err)
		}
	}
	return nil
}
