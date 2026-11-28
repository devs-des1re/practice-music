package stems

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const pretendKey = "PM_PRETEND_SEPARATOR"

func TestMain(m *testing.M) {
	switch os.Getenv(pretendKey) {
	case "":
		os.Exit(m.Run())
	case "works":
		fmt.Println(`{"stage":"reading"}`)
		fmt.Println(`{"stage":"done","frames":44100}`)
	case "refuses":
		fmt.Println(`{"stage":"error","message":"the song has no sound in it"}`)
		os.Exit(1)
	case "crashes":
		fmt.Println(`{"stage":"preparing","total":3}`)
		fmt.Fprintln(os.Stderr, "first\nmemory allocation failed")
		os.Exit(2)
	case "silent":
	case "waits":
		fmt.Println(`{"stage":"separating","total":9}`)
		_, _ = io.Copy(io.Discard, os.Stdin)
		time.Sleep(30 * time.Second)
	}
	os.Exit(0)
}

func pretend(ctx context.Context, behaviour string) *exec.Cmd {
	command := exec.CommandContext(ctx, os.Args[0])
	command.Env = append(os.Environ(), pretendKey+"="+behaviour)
	return command
}

func TestTheSeparatorsResultOrReasonComesBack(t *testing.T) {
	ctx := context.Background()
	frames, err := Run(ctx, pretend(ctx, "works"), func(Progress) {})
	if err != nil || frames != 44100 {
		t.Fatalf("%d %v", frames, err)
	}
	for behaviour, want := range map[string]string{
		"refuses": "the song has no sound in it",
		"crashes": "memory allocation failed",
		"silent":  "it ended without a result",
	} {
		_, err := Run(ctx, pretend(ctx, behaviour), func(Progress) {})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", behaviour, err)
		}
	}
	if _, err := Run(ctx, exec.Command("definitely-not-a-real-separator"), func(Progress) {}); err == nil {
		t.Error("a missing separator must fail")
	}
}

func TestCancellingStopsTheSeparator(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := time.Now()
	_, err := Run(ctx, pretend(ctx, "waits"), func(Progress) { cancel() })
	if !errors.Is(err, context.Canceled) || time.Since(started) > 15*time.Second {
		t.Fatalf("%v after %s", err, time.Since(started))
	}
}
