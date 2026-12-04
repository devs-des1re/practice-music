//go:build !windows

package secret

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/zalando/go-keyring"
)

const (
	service = "PracticeMusic"
	prefix  = "keyring:"
)

var Description = keyringPlace() + ". The settings file only holds a reference to it"

func keyringPlace() string {
	if runtime.GOOS == "darwin" {
		return "Kept in your macOS Keychain"
	}
	return "Kept in your desktop keyring through the Secret Service"
}

func keyringName() string {
	if runtime.GOOS == "darwin" {
		return "macOS Keychain"
	}
	return "desktop keyring (such as GNOME Keyring or KWallet)"
}

func Seal(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("there is nothing to protect")
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	name := hex.EncodeToString(id)
	if err := keyring.Set(service, name, string(plain)); err != nil {
		return nil, fmt.Errorf("the %s could not be reached, so nothing was saved. Unlock or install it and try again: %w", keyringName(), err)
	}
	return []byte(prefix + name), nil
}

func Open(sealed []byte) ([]byte, error) {
	if len(sealed) == 0 {
		return nil, errors.New("there is nothing to open")
	}
	name, kept := strings.CutPrefix(string(sealed), prefix)
	if !kept {
		return append([]byte(nil), sealed...), nil
	}
	value, err := keyring.Get(service, name)
	if err != nil {
		return nil, fmt.Errorf("the %s did not return the saved value: %w", keyringName(), err)
	}
	return []byte(value), nil
}

func Protected(sealed []byte) bool {
	return strings.HasPrefix(string(sealed), prefix)
}

func Forget(sealed []byte) {
	if name, kept := strings.CutPrefix(string(sealed), prefix); kept {
		_ = keyring.Delete(service, name)
	}
}
