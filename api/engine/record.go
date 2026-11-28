package engine

import (
	"context"
	"encoding/json"
)

type RecordingFrame struct {
	Recording bool    `json:"recording"`
	Path      string  `json:"path"`
	Frames    int64   `json:"frames"`
	Seconds   float64 `json:"seconds"`
	Dropped   int64   `json:"dropped"`
	Error     string  `json:"error"`
}

func DecodeRecording(data json.RawMessage) (RecordingFrame, error) {
	var f RecordingFrame
	err := json.Unmarshal(data, &f)
	return f, err
}

func (s *Supervisor) RecordStart(ctx context.Context, path string) error {
	return s.Call(ctx, "record_start", map[string]any{"path": path}, nil)
}

func (s *Supervisor) RecordStop(ctx context.Context) (RecordingFrame, error) {
	var f RecordingFrame
	err := s.Call(ctx, "record_stop", nil, &f)
	return f, err
}
