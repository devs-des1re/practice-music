package windowicon

import (
	"slices"
	"sync"
	"syscall"
	"unsafe"
)

const (
	supported = true

	messageSetIcon  = 0x0080
	iconSmall       = 0
	iconBig         = 1
	metricBigWidth  = 11
	metricTinyWidth = 49
	iconVersion     = 0x00030000
	abortIfHung     = 0x0002
	sendTimeoutMs   = 2000
	baseDPI         = 96
)

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	enumWindows     = user32.NewProc("EnumWindows")
	windowProcess   = user32.NewProc("GetWindowThreadProcessId")
	className       = user32.NewProc("GetClassNameW")
	dpiForWindow    = user32.NewProc("GetDpiForWindow")
	metricForDPI    = user32.NewProc("GetSystemMetricsForDpi")
	iconFromImage   = user32.NewProc("CreateIconFromResourceEx")
	sendWithTimeout = user32.NewProc("SendMessageTimeoutW")

	scanLock     sync.Mutex
	scanOwners   []int
	scanFound    []uintptr
	scanCallback = sync.OnceValue(func() uintptr { return syscall.NewCallback(collect) })

	made = map[int]uintptr{}
)

func collect(window, _ uintptr) uintptr {
	var owner uint32
	_, _, _ = windowProcess.Call(window, uintptr(unsafe.Pointer(&owner)))
	if !slices.Contains(scanOwners, int(owner)) {
		return 1
	}
	var name [64]uint16
	length, _, _ := className.Call(window, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if syscall.UTF16ToString(name[:length]) == windowClass {
		scanFound = append(scanFound, window)
	}
	return 1
}

func windowsOf(owners []int) []uintptr {
	scanOwners, scanFound = owners, nil
	_, _, _ = enumWindows.Call(scanCallback(), 0)
	return scanFound
}

func sizeFor(window uintptr, metric, fallback int) int {
	if dpiForWindow.Find() != nil || metricForDPI.Find() != nil {
		return fallback
	}
	dpi, _, _ := dpiForWindow.Call(window)
	if dpi == 0 {
		dpi = baseDPI
	}
	size, _, _ := metricForDPI.Call(uintptr(metric), dpi)
	if size == 0 {
		return fallback
	}
	return int(size)
}

func handleFor(size int) uintptr {
	if handle, ok := made[size]; ok {
		return handle
	}
	data, err := picture(size)
	if err != nil || len(data) == 0 {
		return 0
	}
	handle, _, _ := iconFromImage.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 1, iconVersion, uintptr(size), uintptr(size), 0)
	if handle != 0 {
		made[size] = handle
	}
	return handle
}

func apply(owners []int) int {
	scanLock.Lock()
	defer scanLock.Unlock()
	done := 0
	for _, window := range windowsOf(owners) {
		small := handleFor(sizeFor(window, metricTinyWidth, 16))
		big := handleFor(sizeFor(window, metricBigWidth, 32))
		if small == 0 || big == 0 {
			continue
		}
		var reply uintptr
		first, _, _ := sendWithTimeout.Call(window, messageSetIcon, iconSmall, small, abortIfHung, sendTimeoutMs, uintptr(unsafe.Pointer(&reply)))
		second, _, _ := sendWithTimeout.Call(window, messageSetIcon, iconBig, big, abortIfHung, sendTimeoutMs, uintptr(unsafe.Pointer(&reply)))
		if first != 0 && second != 0 {
			done++
		}
	}
	return done
}
