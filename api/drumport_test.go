package api

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"practice-music/api/engine"
)

type fakeMidi struct {
	ports   []string
	open    string
	busy    bool
	listErr error
	calls   []string
}

func (f *fakeMidi) MidiPorts(context.Context) (engine.MidiPorts, error) {
	return engine.MidiPorts{Ports: slices.Clone(f.ports), Open: f.open}, f.listErr
}

func (f *fakeMidi) MidiOpen(_ context.Context, port string) error {
	f.calls = append(f.calls, port)
	f.open = ""
	if port != "" && f.busy {
		return errors.New("could not open " + port)
	}
	f.open = port
	return nil
}

func check(t *testing.T, devices *fakeMidi, reconnect bool) portResult {
	t.Helper()
	result, err := syncDrumPort(context.Background(), devices, "e-drum", reconnect)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestADrumModuleSwitchedOnAfterTheAppIsConnectedByTheNextCheck(t *testing.T) {
	devices := &fakeMidi{}
	if got := check(t, devices, false); got.Open != "" || got.Problem != "e-drum is not connected." || len(devices.calls) != 0 {
		t.Fatalf("%+v %v", got, devices.calls)
	}
	devices.ports = []string{"e-drum"}
	if got := check(t, devices, false); got.Open != "e-drum" || got.Problem != "" {
		t.Fatalf("%+v", got)
	}
}

func TestAWorkingConnectionIsLeftAlone(t *testing.T) {
	devices := &fakeMidi{ports: []string{"e-drum"}}
	for range 5 {
		check(t, devices, false)
	}
	if !slices.Equal(devices.calls, []string{"e-drum"}) {
		t.Fatalf("opened again and again: %v", devices.calls)
	}
	check(t, devices, true)
	if len(devices.calls) != 2 {
		t.Fatalf("asking to reconnect must reopen: %v", devices.calls)
	}
}

func TestAPortThatWouldNotOpenIsTriedAgain(t *testing.T) {
	devices := &fakeMidi{ports: []string{"e-drum"}, busy: true}
	if got := check(t, devices, false); got.Open != "" || got.Problem != "could not open e-drum" {
		t.Fatalf("%+v", got)
	}
	devices.busy = false
	if got := check(t, devices, false); got.Open != "e-drum" || got.Problem != "" {
		t.Fatalf("%+v", got)
	}
}

func TestUnpluggingClosesAndPluggingBackInReconnects(t *testing.T) {
	devices := &fakeMidi{ports: []string{"e-drum"}}
	check(t, devices, false)
	devices.ports = nil
	if got := check(t, devices, false); got.Open != "" || got.Problem == "" || devices.open != "" {
		t.Fatalf("%+v open=%q", got, devices.open)
	}
	devices.ports = []string{"other", "e-drum"}
	if got := check(t, devices, false); got.Open != "e-drum" {
		t.Fatalf("%+v", got)
	}
}

func TestChoosingNoInputClosesTheOpenOne(t *testing.T) {
	if step, problem := planDrumPort("", "e-drum", []string{"e-drum"}, false); step != portClose || problem != "" {
		t.Fatal(step, problem)
	}
	if step, _ := planDrumPort("", "", nil, true); step != portKeep {
		t.Fatal(step)
	}
}

func TestAListThatCannotBeReadChangesNothing(t *testing.T) {
	devices := &fakeMidi{listErr: errors.New("engine request timed out")}
	if _, err := syncDrumPort(context.Background(), devices, "e-drum", false); err == nil || len(devices.calls) != 0 {
		t.Fatalf("%v %v", err, devices.calls)
	}
}

func TestTheWatchKeepsChecking(t *testing.T) {
	seen := make(chan struct{}, 8)
	go watchDrumPort(5*time.Millisecond, func() {
		select {
		case seen <- struct{}{}:
		default:
		}
	})
	for range 3 {
		select {
		case <-seen:
		case <-time.After(2 * time.Second):
			t.Fatal("the watch stopped checking")
		}
	}
}
