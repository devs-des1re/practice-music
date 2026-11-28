package engine

import (
	"context"
	"encoding/json"
	"os/exec"
)

type StemChannel struct {
	DB   float64 `json:"db"`
	Mute bool    `json:"mute"`
	Solo bool    `json:"solo"`
}

type StemsFrame struct {
	Path   string `json:"path"`
	Active bool   `json:"active"`
	Error  string `json:"error"`
}

func DecodeStems(data json.RawMessage) (StemsFrame, error) {
	var f StemsFrame
	err := json.Unmarshal(data, &f)
	return f, err
}

func (s *Supervisor) PlayerStems(ctx context.Context, folder, path string) error {
	return s.Call(ctx, "player_stems", map[string]string{"folder": folder, "path": path}, nil)
}

func ToolCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	applyProcAttr(cmd)
	return cmd
}
