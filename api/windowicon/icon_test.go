package windowicon

import (
	"bytes"
	"image/png"
	"testing"
	"time"
)

func TestEveryWindowIconSizeIsASquarePictureOfThatSize(t *testing.T) {
	for _, size := range sizes {
		data, err := picture(size)
		if err != nil {
			t.Fatal(err)
		}
		config, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width != size || config.Height != size {
			t.Fatalf("%d: %+v %v", size, config, err)
		}
	}
}

func TestTheClosestPictureAtLeastAsLargeIsChosen(t *testing.T) {
	for wanted, want := range map[int]int{1: 16, 16: 16, 17: 20, 30: 32, 33: 40, 64: 64, 96: 256, 999: 256} {
		if got := nearest(wanted); got != want {
			t.Errorf("%d gave %d, want %d", wanted, got, want)
		}
	}
}

func TestItKeepsLookingUntilTheWindowAppears(t *testing.T) {
	tries, waited := 0, time.Duration(0)
	found := keepTrying(func() int {
		tries++
		if tries == 4 {
			return 1
		}
		return 0
	}, time.Second, 10*time.Second, func(d time.Duration) { waited += d })
	if !found || tries != 4 || waited != 3*time.Second {
		t.Fatalf("found=%v tries=%d waited=%s", found, tries, waited)
	}
	tries = 0
	if keepTrying(func() int { tries++; return 0 }, time.Second, 3*time.Second, func(time.Duration) {}) || tries != 4 {
		t.Fatalf("it must give up, tried %d times", tries)
	}
}
