package api

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"practice-music/api/library"
	"practice-music/api/logger"
	"practice-music/api/media"
	"practice-music/api/packages"
	"practice-music/api/refusal"
)

var (
	lib      *library.DB
	thumbDir string
	toolsDir string
	importMu sync.Mutex
)

func errLibrary() error {
	return errors.New("the library database could not be opened")
}

func mediaTools() media.Tools {
	if manager := packageStore(); manager != nil {
		if found := manager.Locate(packages.FFmpeg); found.Where != packages.Missing {
			return media.Tools{FFmpeg: found.Programs["ffmpeg"], FFprobe: found.Programs["ffprobe"]}
		}
	}
	return media.LocateTools(toolsDir)
}

func libraryFolders() ([]string, bool, error) {
	doc, _, err := store.Load()
	if err != nil {
		return nil, false, err
	}
	return doc.Library.Folders, doc.Library.NormalizeOnImport, nil
}

func libraryHome() (string, error) {
	folders, _, err := libraryFolders()
	if err != nil {
		return "", err
	}
	if len(folders) == 0 {
		return "", refusal.New("add a library folder in Settings first")
	}
	return folders[0], nil
}

func bootMedia(dir string) {
	toolsDir = filepath.Join(dir, "tools")
	thumbDir = filepath.Join(dir, "thumbs")
	db, err := library.Open(filepath.Join(dir, "library.db"))
	if err != nil {
		logger.Errorf("library database: %v", err)
		return
	}
	lib = db
	go launchTasks()
}

func launchTasks() {
	if _, err := rescan(); err != nil {
		logger.Warnf("initial library scan: %v", err)
	}
}

func attachThumb(id int64) {
	song, err := lib.Get(id)
	if err != nil {
		return
	}
	t := mediaTools()
	if t.FFmpeg == "" {
		return
	}
	name, err := t.MakeThumb(song, thumbDir)
	if err == nil {
		_ = lib.SetThumb(id, name)
	}
	if side := media.Sidecar(song.Path); side != "" {
		_ = os.Remove(side)
	}
}

func finishNewFile(path, sourceURL string, normalise bool) (int64, error) {
	t := mediaTools()
	if kind, ok := library.KindOf(path); ok && kind == "audio" && normalise && t.FFmpeg != "" {
		normalised, err := t.Normalise(context.Background(), path)
		if err != nil {
			logger.Warnf("loudness normalisation failed for %s: %v", filepath.Base(path), err)
		} else if normalised != path {
			if old, ferr := lib.Files(); ferr == nil {
				if st, ok := old[path]; ok {
					_ = lib.RemoveIDs([]int64{st.ID})
				}
			}
			path = normalised
		}
	}
	id, err := lib.IndexFile(path, t, sourceURL)
	if id == 0 {
		return 0, err
	}
	attachThumb(id)
	return id, nil
}

func rescan() (library.ScanResult, error) {
	if lib == nil {
		return library.ScanResult{}, errLibrary()
	}
	folders, _, err := libraryFolders()
	if err != nil {
		return library.ScanResult{}, err
	}
	res, err := lib.Scan(folders, mediaTools(), nil)
	if err != nil {
		return res, err
	}
	for _, id := range res.Added {
		attachThumb(id)
	}
	if len(res.Added) > 0 || res.Removed > 0 || res.Updated > 0 {
		bumpLibrary()
	}
	return res, nil
}

func uniquePath(dir, name string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	candidate := filepath.Join(dir, name)
	for i := 2; ; i++ {
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
		candidate = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}

func thumbDataURL(name string) string {
	if name == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(thumbDir, name))
	if err != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)
}
