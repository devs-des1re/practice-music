package bundle

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"practice-music/api/drums"
	"practice-music/api/refusal"
	"practice-music/api/trainer"
)

const (
	settingsEntry  = "settings.json"
	maxSoundBytes  = 64 << 20
	maxSoundsBytes = 512 << 20
	maxSoundFiles  = 480
	maxNameRunes   = 80
	maxCharts      = 500
	maxChartBytes  = 4 << 20
)

var chartEntry = regexp.MustCompile(`^charts/[0-9]{1,4}\.json$`)

var soundEntry = regexp.MustCompile(`^sounds/[0-9a-f]{64}\.(wav|flac|ogg|mp3|aif|aiff)$`)

type SoundFile struct {
	Path   string `json:"path"`
	Entry  string `json:"entry"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

func padFiles(d *drums.Settings) []string {
	out := []string{}
	if d == nil {
		return out
	}
	for _, pad := range d.Pads {
		for _, path := range pad.Files {
			if !slices.Contains(out, path) {
				out = append(out, path)
			}
		}
	}
	return out
}

func hashFile(path string) (string, int64, error) {
	handle, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer handle.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(handle, maxSoundBytes+1))
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

func Pack(out io.Writer, b Bundle) (int, []string, error) {
	notes := []string{}
	files := []SoundFile{}
	sources := map[string]string{}
	total := int64(0)
	for _, path := range padFiles(b.Drums) {
		name := baseName(path)
		if !drums.IsSoundFile(path) {
			continue
		}
		sum, size, err := hashFile(path)
		switch {
		case err != nil:
			notes = append(notes, fmt.Sprintf("The sound %s could not be read, so it is not in the backup.", name))
			continue
		case size > maxSoundBytes:
			notes = append(notes, fmt.Sprintf("The sound %s is too large, so it is not in the backup.", name))
			continue
		case len(files) >= maxSoundFiles || total+size > maxSoundsBytes:
			notes = append(notes, fmt.Sprintf("The backup is full, so the sound %s is not in it.", name))
			continue
		}
		entry := "sounds/" + sum + strings.ToLower(filepath.Ext(path))
		if _, seen := sources[entry]; !seen {
			sources[entry] = path
			total += size
		}
		files = append(files, SoundFile{Path: path, Entry: entry, Bytes: size, SHA256: sum})
	}
	b.Sounds = files
	data, err := Encode(b)
	if err != nil {
		return 0, nil, err
	}
	archive := zip.NewWriter(out)
	writer, err := archive.Create(settingsEntry)
	if err != nil {
		return 0, nil, err
	}
	if _, err := writer.Write(data); err != nil {
		return 0, nil, err
	}
	for i, chart := range b.Charts {
		if i >= maxCharts {
			notes = append(notes, "The backup is full, so some trainer charts are not in it.")
			break
		}
		encoded, err := json.Marshal(chart)
		if err != nil {
			return 0, nil, err
		}
		writer, err := archive.Create(fmt.Sprintf("charts/%d.json", i))
		if err != nil {
			return 0, nil, err
		}
		if _, err := writer.Write(encoded); err != nil {
			return 0, nil, err
		}
	}
	entries := make([]string, 0, len(sources))
	for entry := range sources {
		entries = append(entries, entry)
	}
	slices.Sort(entries)
	for _, entry := range entries {
		writer, err := archive.CreateHeader(&zip.FileHeader{Name: entry, Method: zip.Store})
		if err != nil {
			return 0, nil, err
		}
		handle, err := os.Open(sources[entry])
		if err != nil {
			return 0, nil, fmt.Errorf("read %s: %w", baseName(sources[entry]), err)
		}
		_, err = io.Copy(writer, io.LimitReader(handle, maxSoundBytes))
		handle.Close()
		if err != nil {
			return 0, nil, fmt.Errorf("add %s: %w", baseName(sources[entry]), err)
		}
	}
	if err := archive.Close(); err != nil {
		return 0, nil, err
	}
	return len(entries), notes, nil
}

func baseName(path string) string {
	return path[strings.LastIndexAny(path, `/\`)+1:]
}

func safeName(path, ext string) string {
	name := baseName(path)
	if at := strings.LastIndex(name, "."); at >= 0 {
		name = name[:at]
	}
	kept := []rune{}
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" -_()", r) {
			kept = append(kept, r)
		}
		if len(kept) == maxNameRunes {
			break
		}
	}
	clean := strings.TrimSpace(string(kept))
	if clean == "" {
		clean = "sound"
	}
	return clean + ext
}

func extract(source *zip.File, target, want string) error {
	if sum, _, err := hashFile(target); err == nil && sum == want {
		return nil
	}
	reader, err := source.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	handle, err := os.CreateTemp(filepath.Dir(target), ".restore-*")
	if err != nil {
		return err
	}
	temporary := handle.Name()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(handle, hash), io.LimitReader(reader, maxSoundBytes+1))
	if cerr := handle.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
	case size > maxSoundBytes:
		err = errors.New("it is too large")
	case hex.EncodeToString(hash.Sum(nil)) != want:
		err = errors.New("it does not match the backup")
	default:
		err = os.Rename(temporary, target)
	}
	if err != nil {
		_ = os.Remove(temporary)
	}
	return err
}

func restoreSounds(b *Bundle, entries map[string]*zip.File, folder string) []string {
	notes := []string{}
	moved := map[string]string{}
	total := int64(0)
	for i, sound := range b.Sounds {
		name := baseName(sound.Path)
		if i >= maxSoundFiles {
			break
		}
		if !soundEntry.MatchString(sound.Entry) || sound.Entry != "sounds/"+sound.SHA256+filepath.Ext(sound.Entry) {
			notes = append(notes, fmt.Sprintf("The sound %s in that backup is not usable.", name))
			continue
		}
		if filepath.IsAbs(sound.Path) {
			if sum, _, err := hashFile(sound.Path); err == nil && sum == sound.SHA256 {
				moved[sound.Path] = sound.Path
				continue
			} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
				notes = append(notes, fmt.Sprintf("The copy of %s on this computer could not be read.", name))
			}
		}
		source := entries[sound.Entry]
		if source == nil {
			notes = append(notes, fmt.Sprintf("The sound %s is missing from the backup.", name))
			continue
		}
		total += int64(source.UncompressedSize64)
		if total > maxSoundsBytes {
			notes = append(notes, "The backup holds more sound than can be restored.")
			break
		}
		target := filepath.Join(folder, sound.SHA256[:16], safeName(sound.Path, filepath.Ext(sound.Entry)))
		if err := extract(source, target, sound.SHA256); err != nil {
			notes = append(notes, fmt.Sprintf("The sound %s could not be restored: %v.", name, err))
			continue
		}
		moved[sound.Path] = target
	}
	if b.Drums != nil {
		for i := range b.Drums.Pads {
			for j, path := range b.Drums.Pads[i].Files {
				if to, ok := moved[path]; ok {
					b.Drums.Pads[i].Files[j] = to
				}
			}
		}
	}
	return notes
}

func Open(path, soundFolder, home string) (Bundle, []string, error) {
	handle, err := os.Open(path)
	if err != nil {
		return Bundle{}, nil, refusal.New("that file cannot be opened")
	}
	defer handle.Close()
	start := make([]byte, 4)
	if _, err := io.ReadFull(handle, start); err != nil || !bytes.Equal(start, []byte("PK\x03\x04")) {
		if _, err := handle.Seek(0, io.SeekStart); err != nil {
			return Bundle{}, nil, err
		}
		b, err := Decode(handle, home)
		if err != nil {
			return Bundle{}, nil, err
		}
		b.finishDrums()
		return b, []string{}, nil
	}
	info, err := handle.Stat()
	if err != nil {
		return Bundle{}, nil, err
	}
	archive, err := zip.NewReader(handle, info.Size())
	if err != nil {
		return Bundle{}, nil, refusal.New("that backup is damaged")
	}
	entries := map[string]*zip.File{}
	for _, file := range archive.File {
		entries[file.Name] = file
	}
	document := entries[settingsEntry]
	if document == nil {
		return Bundle{}, nil, refusal.New("that file is not a PracticeMusic backup")
	}
	reader, err := document.Open()
	if err != nil {
		return Bundle{}, nil, refusal.New("that backup is damaged")
	}
	defer reader.Close()
	b, err := Decode(reader, home)
	if err != nil {
		return Bundle{}, nil, err
	}
	notes := restoreSounds(&b, entries, soundFolder)
	notes = append(notes, readCharts(&b, archive.File)...)
	b.finishDrums()
	return b, notes, nil
}

func readCharts(b *Bundle, files []*zip.File) []string {
	notes := []string{}
	damaged := 0
	for _, file := range files {
		if !chartEntry.MatchString(file.Name) || len(b.Charts) >= maxCharts {
			continue
		}
		chart, err := readChart(file)
		if err != nil {
			damaged++
			continue
		}
		b.Charts = append(b.Charts, chart)
	}
	if damaged > 0 {
		notes = append(notes, fmt.Sprintf("%d trainer charts in that backup are damaged and were skipped.", damaged))
	}
	return notes
}

func readChart(file *zip.File) (trainer.Chart, error) {
	var chart trainer.Chart
	reader, err := file.Open()
	if err != nil {
		return chart, err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, maxChartBytes+1))
	if err != nil {
		return chart, err
	}
	if len(data) > maxChartBytes {
		return chart, errors.New("too large")
	}
	if err := json.Unmarshal(data, &chart); err != nil {
		return chart, err
	}
	return chart, chart.Normalize()
}

func (b *Bundle) finishDrums() {
	if b.Drums == nil {
		return
	}
	clean := drums.Normalize(*b.Drums)
	b.Drums = &clean
}
