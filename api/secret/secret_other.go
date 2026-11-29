//go:build !windows

package secret

import "errors"

const Description = "Kept unencrypted in a file that only your user account can read"

func Seal(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("there is nothing to protect")
	}
	return append([]byte(nil), plain...), nil
}

func Open(sealed []byte) ([]byte, error) { return Seal(sealed) }
