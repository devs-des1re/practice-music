package api

import (
	"context"
	"fmt"
	"slices"
	"time"

	"practice-music/api/engine"
	"practice-music/api/logger"
)

const drumWatchEvery = 2 * time.Second

var lastPortFailure string

type portStep int

const (
	portKeep portStep = iota
	portOpen
	portClose
)

type midiDevices interface {
	MidiPorts(ctx context.Context) (engine.MidiPorts, error)
	MidiOpen(ctx context.Context, port string) error
}

type portResult struct {
	Ports   []string
	Open    string
	Problem string
}

func planDrumPort(wanted, open string, ports []string, reconnect bool) (portStep, string) {
	closing := portKeep
	if open != "" {
		closing = portClose
	}
	switch {
	case wanted == "":
		return closing, ""
	case !slices.Contains(ports, wanted):
		return closing, fmt.Sprintf("%s is not connected.", wanted)
	case open == wanted && !reconnect:
		return portKeep, ""
	}
	return portOpen, ""
}

func syncDrumPort(ctx context.Context, devices midiDevices, wanted string, reconnect bool) (portResult, error) {
	found, err := devices.MidiPorts(ctx)
	if err != nil {
		return portResult{}, err
	}
	step, problem := planDrumPort(wanted, found.Open, found.Ports, reconnect)
	result := portResult{Ports: found.Ports, Open: found.Open, Problem: problem}
	switch step {
	case portClose:
		result.Open = ""
		if err := devices.MidiOpen(ctx, ""); err != nil {
			return portResult{}, err
		}
	case portOpen:
		result.Open = wanted
		if err := devices.MidiOpen(ctx, wanted); err != nil {
			result.Open, result.Problem = "", err.Error()
		}
	}
	return result, nil
}

func showDrumPort(result portResult) {
	drumMu.Lock()
	same := drumStatus.Open == result.Open && drumStatus.PortError == result.Problem && slices.Equal(drumStatus.Ports, result.Ports)
	before := drumStatus
	drumMu.Unlock()
	if same {
		return
	}
	if result.Problem != "" && result.Problem != before.PortError {
		logger.Warnf("the MIDI input: %s", result.Problem)
	}
	if result.Open != "" && result.Open != before.Open {
		logger.Infof("MIDI input %s connected", result.Open)
	}
	drumUpdate(func(s *DrumState) { s.Ports, s.Open, s.PortError = result.Ports, result.Open, result.Problem })
}

func openDrumPort(reconnect bool) {
	if !engineReady() {
		return
	}
	drumApply.Lock()
	defer drumApply.Unlock()
	ctx, cancel := drumCtx()
	defer cancel()
	result, err := syncDrumPort(ctx, sup, drumSnapshot().Port, reconnect)
	if err != nil {
		if err.Error() != lastPortFailure {
			logger.Warnf("the MIDI inputs could not be checked: %v", err)
		}
		lastPortFailure = err.Error()
		if reconnect {
			drumUpdate(func(s *DrumState) { s.PortError = err.Error() })
		}
		return
	}
	lastPortFailure = ""
	showDrumPort(result)
}

func watchDrumPort(every time.Duration, check func()) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for range ticker.C {
		check()
	}
}
