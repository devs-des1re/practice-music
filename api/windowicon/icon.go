package windowicon

import (
	"embed"
	"fmt"
	"os"
	"slices"
	"time"
)

const (
	windowClass = "KrateNativeWindow"
	retryEvery  = 250 * time.Millisecond
	retryFor    = 60 * time.Second
)

//go:embed sizes/*.png
var images embed.FS

var sizes = []int{16, 20, 24, 32, 40, 48, 64, 256}

func nearest(wanted int) int {
	at, _ := slices.BinarySearch(sizes, wanted)
	if at >= len(sizes) {
		at = len(sizes) - 1
	}
	return sizes[at]
}

func picture(wanted int) ([]byte, error) {
	return images.ReadFile(fmt.Sprintf("sizes/%d.png", nearest(wanted)))
}

func keepTrying(apply func() int, every, limit time.Duration, wait func(time.Duration)) bool {
	for waited := time.Duration(0); waited <= limit; waited += every {
		if apply() > 0 {
			return true
		}
		wait(every)
	}
	return false
}

func Keep(report func(found bool)) {
	if !supported {
		return
	}
	owners := []int{os.Getpid(), os.Getppid()}
	go func() {
		report(keepTrying(func() int { return apply(owners) }, retryEvery, retryFor, time.Sleep))
	}()
}
