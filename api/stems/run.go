package stems

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

const (
	StageReading    = "reading"
	StagePreparing  = "preparing"
	StageSeparating = "separating"
	StageParts      = "parts"
	stageDone       = "done"
	stageError      = "error"
	keptErrorBytes  = 2000
)

type Progress struct {
	Stage   string   `json:"stage"`
	Done    int      `json:"done"`
	Total   int      `json:"total"`
	Frames  int64    `json:"frames"`
	Message string   `json:"message"`
	Percent float64  `json:"percent"`
	Ready   []int64  `json:"ready"`
	Parts   []string `json:"parts"`
	Backend string   `json:"backend"`
}

type tail struct {
	text []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.text = append(t.text, p...)
	if len(t.text) > keptErrorBytes {
		t.text = t.text[len(t.text)-keptErrorBytes:]
	}
	return len(p), nil
}

func lastLine(text []byte) string {
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func Follow(output io.Reader, notify func(Progress)) (Progress, error) {
	var final Progress
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		var next Progress
		if json.Unmarshal(scanner.Bytes(), &next) != nil || next.Stage == "" {
			continue
		}
		switch next.Stage {
		case stageDone, stageError:
			final = next
		default:
			notify(next)
		}
	}
	return final, scanner.Err()
}

func Run(ctx context.Context, command *exec.Cmd, notify func(Progress)) (int64, error) {
	output, err := command.StdoutPipe()
	if err != nil {
		return 0, err
	}
	lifeline, err := command.StdinPipe()
	if err != nil {
		return 0, err
	}
	defer lifeline.Close()
	problems := &tail{}
	command.Stderr = problems
	if err := command.Start(); err != nil {
		return 0, fmt.Errorf("the separator could not be started: %w", err)
	}
	final, readErr := Follow(output, notify)
	waitErr := command.Wait()
	switch {
	case ctx.Err() != nil:
		return 0, ctx.Err()
	case final.Stage == stageError:
		return 0, errors.New(final.Message)
	case waitErr == nil && readErr == nil && final.Stage == stageDone && final.Frames > 0:
		return final.Frames, nil
	}
	detail := lastLine(problems.text)
	if detail == "" && waitErr != nil {
		detail = waitErr.Error()
	}
	if detail == "" {
		detail = "it ended without a result"
	}
	return 0, fmt.Errorf("the separator stopped (%s). It may have run out of memory", detail)
}
