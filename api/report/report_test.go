package report

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var (
	testInfo = Info{Version: "1.2.3", Environment: "development", OS: "windows", Arch: "amd64"}
	testTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
)

func TestADSNBecomesTheEnvelopeAddress(t *testing.T) {
	target, err := ParseDSN(" https://abc123@errors.example.com/7 ")
	if err != nil || target.Endpoint != "https://errors.example.com/api/7/envelope/" || target.Key != "abc123" {
		t.Fatalf("%+v %v", target, err)
	}
	nested, err := ParseDSN("http://k@localhost:8080/base/path/42")
	if err != nil || nested.Endpoint != "http://localhost:8080/base/path/api/42/envelope/" {
		t.Fatalf("%+v %v", nested, err)
	}
	for _, bad := range []string{"", "errors.example.com/7", "https://errors.example.com/7", "https://k@errors.example.com/", "https://k@errors.example.com/abc", "ftp://k@host/1"} {
		if _, err := ParseDSN(bad); !errors.Is(err, ErrBadAddress) {
			t.Fatalf("%q was accepted", bad)
		}
	}
}

func TestPersonalPathsAndTokensAreRemoved(t *testing.T) {
	home := `C:\Users\Jo Smith`
	cases := map[string]string{
		`open C:\Users\Jo Smith\Music\a.mp3: denied`:              `open ~\Music\a.mp3: denied`,
		`open c:/users/jo smith/Music/a.mp3`:                      `open ~/Music/a.mp3`,
		`"C:\\Users\\Jo Smith\\x"`:                                `"~\\x"`,
		`C:\Users\Jo Smith`:                                       `~`,
		`D:\Users\pat\file`:                                       `D:\Users\someone\file`,
		`/home/pat/songs/x.wav`:                                   `/home/someone/songs/x.wav`,
		`at f (http://127.0.0.1:5/a.js?krate_token=deadbeef:3:9)`: `at f (http://127.0.0.1:5/a.js:3:9)`,
		`failed with access_token=abc123 today`:                   `failed with access_token=removed today`,
	}
	for in, want := range cases {
		if got := Scrub(in, home); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
	if got := Scrub("/Users/amy/Library/x", "/Users/amy"); got != "~/Library/x" {
		t.Errorf("%q", got)
	}
}

func TestCleaningTrimsAndFillsGaps(t *testing.T) {
	out := Clean(Crash{Message: strings.Repeat("\u00e9", 5000), Stack: "  "}, "")
	if out.Name != "Error" || len([]rune(out.Message)) != maxMessage || out.Stack != "" {
		t.Fatalf("%q %d %q", out.Name, len([]rune(out.Message)), out.Stack)
	}
}

func TestStacksFromBothWebViewsBecomeFramesOldestFirst(t *testing.T) {
	chrome := frames("TypeError: x\n    at inner (krate://app/a.js:10:5)\n    at krate://app/b.js:2:1")
	if len(chrome) != 2 || chrome[1].Function != "inner" || chrome[1].Line != 10 || chrome[0].Filename != "krate://app/b.js" {
		t.Fatalf("%+v", chrome)
	}
	webkit := frames("click@krate://app/a.js:3:7\n@krate://app/b.js:1:2\n[native code]")
	if len(webkit) != 2 || webkit[1].Function != "click" || webkit[1].Column != 7 {
		t.Fatalf("%+v", webkit)
	}
}

type received struct {
	path, auth, kind string
	payload          map[string]any
}

func standIn(t *testing.T, statuses ...int) (Target, *[]received) {
	t.Helper()
	got := &[]received{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		lines := strings.SplitN(string(body), "\n", 3)
		var header struct {
			Type   string `json:"type"`
			Length int    `json:"length"`
		}
		if err := json.Unmarshal([]byte(lines[1]), &header); err != nil {
			t.Error(err)
		}
		payload := map[string]any{}
		if err := json.Unmarshal([]byte(lines[2][:header.Length]), &payload); err != nil {
			t.Error(err)
		}
		*got = append(*got, received{r.URL.Path, r.Header.Get("X-Sentry-Auth"), header.Type, payload})
		if i := len(*got) - 1; i < len(statuses) {
			w.WriteHeader(statuses[i])
		}
	}))
	t.Cleanup(server.Close)
	target, err := ParseDSN(strings.Replace(server.URL, "://", "://secretkey@", 1) + "/3")
	if err != nil {
		t.Fatal(err)
	}
	return target, got
}

func send(target Target, note string) error {
	crash := Clean(Crash{Context: "library action failed", Name: "KrateError", Message: "boom", Stack: "at f (a.js:1:2)", Page: "/"}, "")
	return Submit(context.Background(), http.DefaultClient, target, crash, note, testInfo, testTime)
}

func TestAReportWithANoteArrivesAsAnErrorThenItsFeedback(t *testing.T) {
	target, got := standIn(t)
	if err := send(target, "  I pressed delete  "); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 2 {
		t.Fatalf("%d requests", len(*got))
	}
	event, note := (*got)[0], (*got)[1]
	if event.kind != "event" || event.path != "/api/3/envelope/" || !strings.Contains(event.auth, "sentry_key=secretkey") {
		t.Fatalf("%+v", event)
	}
	if event.payload["release"] != "practicemusic@1.2.3" || event.payload["level"] != "error" {
		t.Fatalf("%+v", event.payload)
	}
	feedback := note.payload["contexts"].(map[string]any)["feedback"].(map[string]any)
	if note.kind != "feedback" || note.payload["type"] != "feedback" || feedback["message"] != "I pressed delete" || feedback["associated_event_id"] != event.payload["event_id"] {
		t.Fatalf("%+v", note.payload)
	}
	if note.payload["event_id"] == event.payload["event_id"] {
		t.Fatal("the note needs its own id")
	}
}

func TestAReportWithoutANoteSendsOnlyTheError(t *testing.T) {
	target, got := standIn(t)
	if err := send(target, "   "); err != nil || len(*got) != 1 {
		t.Fatalf("%v %d", err, len(*got))
	}
}

func TestFailuresAreExplained(t *testing.T) {
	long, got := standIn(t)
	if err := send(long, strings.Repeat("a", MaxFeedback+1)); !errors.Is(err, ErrTooLong) || len(*got) != 0 {
		t.Fatalf("%v %d", err, len(*got))
	}
	busy, _ := standIn(t, http.StatusTooManyRequests)
	if err := send(busy, "x"); !errors.Is(err, ErrBusy) {
		t.Fatalf("%v", err)
	}
	moved, _ := standIn(t, http.StatusFound)
	if err := send(moved, ""); err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("%v", err)
	}
	half, _ := standIn(t, http.StatusOK, http.StatusInternalServerError)
	if err := send(half, "x"); !errors.Is(err, ErrNoteNotSent) {
		t.Fatalf("%v", err)
	}
	gone := Target{Endpoint: "http://127.0.0.1:1/api/1/envelope/", Key: "k"}
	if err := send(gone, ""); err == nil || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("the address must not leak into the message: %v", err)
	}
}
