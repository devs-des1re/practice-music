//go:build windows

package secret

import (
	"errors"
	"syscall"
	"unsafe"
)

const Description = "Encrypted by Windows for your user account"

const noPrompt = 0x1

var (
	crypt32   = syscall.NewLazyDLL("crypt32.dll")
	protect   = crypt32.NewProc("CryptProtectData")
	unprotect = crypt32.NewProc("CryptUnprotectData")
	localFree = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

type blob struct {
	size uint32
	data *byte
}

func through(proc *syscall.LazyProc, in []byte) ([]byte, error) {
	if len(in) == 0 {
		return nil, errors.New("there is nothing to protect")
	}
	source := blob{size: uint32(len(in)), data: &in[0]}
	var out blob
	ok, _, cause := proc.Call(
		uintptr(unsafe.Pointer(&source)), 0, 0, 0, 0, noPrompt, uintptr(unsafe.Pointer(&out)))
	if ok == 0 {
		return nil, cause
	}
	defer localFree.Call(uintptr(unsafe.Pointer(out.data)))
	return append([]byte(nil), unsafe.Slice(out.data, out.size)...), nil
}

func Seal(plain []byte) ([]byte, error) { return through(protect, plain) }

func Open(sealed []byte) ([]byte, error) { return through(unprotect, sealed) }

func Protected(sealed []byte) bool { return len(sealed) > 0 }

func Forget([]byte) {}
