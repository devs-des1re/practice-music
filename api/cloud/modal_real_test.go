//go:build modal

package cloud

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"practice-music/api/separation"
	"practice-music/api/stems"
)

func TestRealModalSplitsSongsInOneContainer(t *testing.T) {
	ref, songs := os.Getenv("PM_CLOUD_IMAGE"), strings.Split(os.Getenv("PM_CLOUD_SONGS"), string(os.PathListSeparator))
	if ref == "" || len(songs) < 2 {
		t.Skip("set PM_CLOUD_IMAGE and two paths in PM_CLOUD_SONGS")
	}
	useProfile = true
	opened, billed := 0, 0.0
	open := func(ctx context.Context, cfg Config) (Box, error) {
		opened++
		return OpenModal(ctx, cfg)
	}
	runner := NewRunner(open, time.Minute, func(gpu string, seconds float64) { billed += Cost(gpu, seconds) })
	defer runner.Close()
	cfg := Config{GPU: os.Getenv("PM_CLOUD_GPU"), Image: ref}
	plans := []separation.Plan{
		{Engine: separation.EngineCloud, Options: separation.Options{Engine: separation.EngineCloud}},
		{Engine: separation.EngineCloud, Options: separation.Options{Engine: separation.EngineCloud, Drums: true}},
	}
	for i, song := range songs[:2] {
		started := time.Now()
		working := filepath.Join(t.TempDir(), "parts")
		var firstReady, done time.Duration
		var stages []string
		job := Job{Input: song, Plan: plans[i], Working: working, Notify: func(p stems.Progress) {
			if len(stages) == 0 || stages[len(stages)-1] != p.Stage {
				stages = append(stages, p.Stage)
			}
			if p.Stage == stems.StageParts && i == 0 {
				runner.Prefetch(songs[1])
			}
			if len(p.Ready) == 2 && firstReady == 0 {
				firstReady = time.Since(started)
			}
		}}
		res, err := runner.Separate(context.Background(), cfg, job)
		done = time.Since(started)
		if err != nil {
			t.Fatalf("song %d: %v (stages %v)", i+1, err, stages)
		}
		t.Logf("song %d: %d parts, %d frames, %s, first part after %.1f s, all after %.1f s, stages %v",
			i+1, len(res.Parts), res.Frames, res.Backend, firstReady.Seconds(), done.Seconds(), stages)
		if firstReady == 0 || firstReady >= done {
			t.Errorf("song %d: no part was ready before the end", i+1)
		}
		for _, name := range res.Parts {
			info, err := os.Stat(partFile(working, name))
			if err != nil || info.Size() != headerBytes+res.Frames*frameBytes {
				t.Errorf("song %d: part %s is wrong: %v", i+1, name, err)
			}
		}
	}
	runner.Close()
	if opened != 1 {
		t.Errorf("opened %d containers for two songs", opened)
	}
	t.Logf("about $%.3f", billed)
}
