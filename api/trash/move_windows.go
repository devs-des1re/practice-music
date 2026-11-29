package trash

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

const (
	deleteOperation  = 3
	silent           = 0x0004
	noConfirmation   = 0x0010
	allowUndo        = 0x0040
	noErrorWindow    = 0x0400
	warnIfPermanent  = 0x4000
	longestShellPath = 259
)

type fileOperation struct {
	window   uintptr
	function uint32
	from     *uint16
	to       *uint16
	flags    uint16
	aborted  int32
	mappings uintptr
	title    *uint16
}

var shellFileOperation = syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW")

func moveFile(path string) error {
	encoded, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	if len(encoded)-1 > longestShellPath {
		return errors.New("the file path is too long for the Recycle Bin, so the file was left where it is")
	}
	list := append(encoded, 0)
	operation := fileOperation{
		function: deleteOperation,
		from:     &list[0],
		flags:    allowUndo | noConfirmation | silent | noErrorWindow | warnIfPermanent,
	}
	code, _, _ := shellFileOperation.Call(uintptr(unsafe.Pointer(&operation)))
	if code != 0 {
		return fmt.Errorf("Windows could not move it to the Recycle Bin (code %d)", code)
	}
	if operation.aborted != 0 {
		return errors.New("moving it to the Recycle Bin was cancelled")
	}
	return nil
}
