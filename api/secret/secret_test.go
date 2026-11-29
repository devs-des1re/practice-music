package secret

import (
	"bytes"
	"runtime"
	"testing"
)

func TestWhatIsSealedCanBeOpenedAgain(t *testing.T) {
	plain := []byte("a value to keep private")
	sealed, err := Seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && bytes.Contains(sealed, plain) {
		t.Fatal("the value was stored as it is")
	}
	opened, err := Open(sealed)
	if err != nil || !bytes.Equal(opened, plain) {
		t.Fatal(err, string(opened))
	}
	if _, err := Seal(nil); err == nil {
		t.Fatal("nothing was sealed")
	}
	if runtime.GOOS == "windows" {
		if _, err := Open([]byte("not sealed by anyone")); err == nil {
			t.Fatal("damaged data was opened")
		}
	}
}
