package stems

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"practice-music/api/persist"
)

func modelRig(t *testing.T, serve string, status int) *Model {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(serve))
	}))
	t.Cleanup(server.Close)
	sum := sha256.Sum256([]byte("the real model"))
	model := NewModel(filepath.Join(t.TempDir(), "models"))
	model.URL, model.Size, model.Digest = server.URL, int64(len("the real model")), hex.EncodeToString(sum[:])
	model.ValidateURL = func(*url.URL) error { return nil }
	return model
}

func TestTheModelIsInstalledOnlyWhenItMatches(t *testing.T) {
	good := modelRig(t, "the real model", http.StatusOK)
	var last int64
	good.OnProgress = func(done int64) { last = done }
	if good.Installed() {
		t.Fatal("nothing should be installed yet")
	}
	if err := good.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !good.Installed() || last != good.Size {
		t.Fatalf("installed %v, progress %d", good.Installed(), last)
	}
	if err := good.Remove(); err != nil || good.Installed() {
		t.Fatalf("%v", err)
	}
	for name, body := range map[string]string{"changed": "the fake model", "short": "the real", "long": "the real model and more"} {
		bad := modelRig(t, body, http.StatusOK)
		if err := bad.Install(context.Background()); err == nil {
			t.Fatalf("%s was accepted", name)
		}
		left, _ := os.ReadDir(bad.Dir)
		if bad.Installed() || len(left) != 0 {
			t.Fatalf("%s left %d files", name, len(left))
		}
	}
	if err := modelRig(t, "x", http.StatusNotFound).Install(context.Background()); err == nil {
		t.Fatal("a missing file must fail")
	}
}

func TestACancelledDownloadLeavesNothing(t *testing.T) {
	model := modelRig(t, "the real model", http.StatusOK)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := model.Install(ctx); err == nil || model.Installed() {
		t.Fatal("a cancelled download must not install")
	}
}

func TestOnlyHuggingFaceAddressesAreTrusted(t *testing.T) {
	for address, ok := range map[string]bool{
		ModelURL:                               true,
		"https://cas-bridge.xethub.hf.co/x":    true,
		"https://cdn-lfs.huggingface.co/x":     true,
		"http://huggingface.co/x":              false,
		"https://huggingface.co.evil.test/x":   false,
		"https://evilhf.co/x":                  false,
		"https://example.com/huggingface.co/x": false,
	} {
		parsed, err := url.Parse(address)
		if err != nil || (requireHuggingFace(parsed) == nil) != ok {
			t.Errorf("%s: expected trusted=%v", address, ok)
		}
	}
	if !strings.Contains(ModelURL, ModelCommit) || len(ModelDigest) != 64 {
		t.Fatal("the model must be pinned to one version and digest")
	}
}

func TestProgressLinesAreFollowed(t *testing.T) {
	var seen []string
	final, err := Follow(strings.NewReader("noise\n{\"stage\":\"reading\"}\n{\"stage\":\"separating\",\"done\":1,\"total\":2}\n{\"stage\":\"done\",\"frames\":9}\n"), func(p Progress) {
		seen = append(seen, p.Stage)
	})
	if err != nil || final.Frames != 9 || strings.Join(seen, ",") != "reading,separating" {
		t.Fatalf("%v %+v %v", err, final, seen)
	}
}

func fakeStems(t *testing.T, folder string, frames int, parts ...string) {
	t.Helper()
	if len(parts) == 0 {
		parts = Names
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range parts {
		if err := os.WriteFile(PartPath(folder, name), make([]byte, wavHeaderSize+frames*4), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func songFile(t *testing.T) (string, Source) {
	t.Helper()
	song := filepath.Join(t.TempDir(), "Song.wav")
	if err := os.WriteFile(song, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	source, err := Describe(song)
	if err != nil {
		t.Fatal(err)
	}
	return song, source
}

func TestInstrumentsAreKeptUntilTheSongChanges(t *testing.T) {
	cache := Cache{Root: t.TempDir()}
	song, before := songFile(t)
	if err := cache.Commit(before, 10, Names, "fast:six"); err == nil {
		t.Fatal("nothing was separated yet")
	}
	fakeStems(t, cache.Working(song), 10)
	if _, ok := cache.Entry(song); ok {
		t.Fatal("unfinished work must not count")
	}
	if err := cache.Commit(before, 10, Names, "fast:six"); err != nil {
		t.Fatal(err)
	}
	entry, ok := cache.Entry(song)
	if !ok || entry.Folder != cache.Folder(song) || entry.Model != "fast:six" || len(entry.Parts) != 6 {
		t.Fatalf("%+v %v", entry, ok)
	}
	mix := FlatMix(6)
	mix[0] = Channel{DB: -60, Mute: true}
	if err := cache.SaveMix(song, Names, mix); err != nil {
		t.Fatal(err)
	}
	fakeStems(t, cache.Working(song), 10)
	if err := cache.Commit(before, 10, Names, "other model"); err != nil || !cache.Mix(song, Names)[0].Mute {
		t.Fatalf("separating again keeps the mix: %v", err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(song, later, later); err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.Entry(song); ok {
		t.Fatal("a changed song needs new instruments")
	}
	fakeStems(t, cache.Working(song), 3)
	cache.Sweep()
	if _, err := os.Stat(cache.Working(song)); !os.IsNotExist(err) {
		t.Fatal("half finished work should be swept")
	}
	if err := cache.Remove(song); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(entry.Folder); !os.IsNotExist(err) {
		t.Fatal("expected the instruments to be removed")
	}
	if _, err := os.Stat(song); err != nil {
		t.Fatal("the song itself must be left alone")
	}
}

func TestInstrumentsSplitByAnOlderVersionStillWork(t *testing.T) {
	cache := Cache{Root: t.TempDir()}
	song, before := songFile(t)
	folder := cache.Folder(song)
	fakeStems(t, folder, 10)
	old := Manifest{Source: before, Model: ModelDigest, Frames: 10}
	if err := persist.Save(filepath.Join(folder, manifestName), old); err != nil {
		t.Fatal(err)
	}
	if err := persist.Save(filepath.Join(folder, mixName), []Channel{{DB: -3}, {Mute: true}, {}, {Solo: true}, {DB: 99}, {}}); err != nil {
		t.Fatal(err)
	}
	entry, ok := cache.Entry(song)
	if !ok || !slices.Equal(entry.Parts, Names) {
		t.Fatalf("%+v %v", entry, ok)
	}
	mix := cache.Mix(song, []string{"drums", "bass", "vocals", "guitar"})
	if mix[0].DB != -3 || !mix[1].Mute || !mix[2].Solo || mix[3].DB != MaxDB {
		t.Fatalf("%+v", mix)
	}
}

func TestAddingTheDrumKitKeepsTheOtherPartsAndFollowsTheDrums(t *testing.T) {
	cache := Cache{Root: t.TempDir()}
	song, before := songFile(t)
	fakeStems(t, cache.Working(song), 10)
	if err := cache.Commit(before, 10, Names, "fast:six"); err != nil {
		t.Fatal(err)
	}
	if err := cache.SaveMix(song, []string{"drums", "bass"}, []Channel{{Mute: true}, {DB: -6}}); err != nil {
		t.Fatal(err)
	}
	if err := cache.Seed(song, Names); err != nil {
		t.Fatal(err)
	}
	fakeStems(t, cache.Working(song), 10, KitNames...)
	all := append(slices.Clone(Names), KitNames...)
	if err := cache.Commit(before, 10, all, "fast:six"); err != nil {
		t.Fatal(err)
	}
	entry, ok := cache.Entry(song)
	if !ok || len(entry.Parts) != 13 || !HasKit(entry.Parts) {
		t.Fatalf("%+v %v", entry, ok)
	}
	playable := Playable(entry.Parts)
	if len(playable) != 12 || slices.Contains(playable, DrumsPart) {
		t.Fatalf("%v", playable)
	}
	mix := cache.Mix(song, playable)
	for i, name := range playable {
		want := Channel{}
		if slices.Contains(KitNames, name) {
			want.Mute = true
		}
		if name == "bass" {
			want.DB = -6
		}
		if mix[i] != want {
			t.Fatalf("%s: %+v", name, mix[i])
		}
	}
	if err := cache.SaveMix(song, []string{"kick"}, []Channel{{}}); err != nil {
		t.Fatal(err)
	}
	again := cache.Mix(song, []string{"kick", "snare", "drums"})
	if again[0].Mute || !again[1].Mute || !again[2].Mute {
		t.Fatalf("%+v", again)
	}
}

func TestOnlyKnownPartsAreAccepted(t *testing.T) {
	for _, bad := range [][]string{{}, {"drums", "drums"}, {"../drums"}, {"banjo"}} {
		if ValidParts(bad) {
			t.Errorf("%v accepted", bad)
		}
	}
	if !ValidParts(append(slices.Clone(Names), KitNames...)) || HasKit(Names) {
		t.Fatal("the full set of parts must be accepted")
	}
	if got := Playable(Names); !slices.Equal(got, Names) {
		t.Fatalf("%v", got)
	}
}

func TestMixesAreAlwaysSensibleChannels(t *testing.T) {
	out := CleanMix([]Channel{{DB: 99}, {DB: -400, Solo: true}, {DB: math.NaN()}}, 6)
	if len(out) != 6 || out[0].DB != MaxDB || out[1].DB != OffDB || !out[1].Solo || out[2].DB != 0 || out[5].DB != 0 {
		t.Fatalf("%+v", out)
	}
}

func TestSpeedsAreLearnedFromFinishedWork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "speed.json")
	speeds := LoadSpeeds(path)
	key := SpeedKey("fast", "auto", false, true, false)
	if _, known := speeds.Estimate(key, 100); known {
		t.Fatal("nothing has been measured")
	}
	if err := speeds.Note(key, 50, 100); err != nil {
		t.Fatal(err)
	}
	if err := speeds.Note(key, 100, 100); err != nil {
		t.Fatal(err)
	}
	if err := speeds.Note(key, 9, 1); err != nil {
		t.Fatal(err)
	}
	if got, known := LoadSpeeds(path).Estimate(key, 200); !known || math.Abs(got-150) > 0.01 {
		t.Fatalf("%v %v", got, known)
	}
	if key == SpeedKey("fast", "auto", false, false, false) || key == SpeedKey("fast", "cpu", false, true, false) {
		t.Fatal("each kind of work is timed on its own")
	}
}
