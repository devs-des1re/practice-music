//go:build !windows

package secret

import (
	"bytes"
	"errors"
	"testing"

	"github.com/zalando/go-keyring"
)

func init() { keyring.MockInit() }

func TestValuesLiveInTheKeyringAndOnlyAReferenceIsKept(t *testing.T) {
	keyring.MockInit()
	sealed, err := Seal([]byte("a value to keep private"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("private")) || !Protected(sealed) {
		t.Fatalf("the value was kept in the reference: %q", sealed)
	}
	opened, err := Open(sealed)
	if err != nil || string(opened) != "a value to keep private" {
		t.Fatal(err, string(opened))
	}
	Forget(sealed)
	if _, err := Open(sealed); err == nil {
		t.Fatal("a forgotten value could still be opened")
	}
}

func TestOldUnprotectedValuesStillOpen(t *testing.T) {
	keyring.MockInit()
	opened, err := Open([]byte("saved before the keyring was used"))
	if err != nil || string(opened) != "saved before the keyring was used" || Protected([]byte("plain")) {
		t.Fatal(err, string(opened))
	}
}

func TestNothingIsSavedWhenTheKeyringIsMissing(t *testing.T) {
	keyring.MockInitWithError(errors.New("no secret service"))
	defer keyring.MockInit()
	if _, err := Seal([]byte("value")); err == nil {
		t.Fatal("a value was sealed without a keyring")
	}
}
