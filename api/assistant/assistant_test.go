package assistant

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testKey = "test-key-not-a-real-one"

func TestAddressesBecomeTheRightEndpoint(t *testing.T) {
	for _, c := range []struct{ kind, address, want string }{
		{KindOpenAI, "", "https://api.openai.com/v1/chat/completions"},
		{KindOpenAI, "http://localhost:11434/v1/", "http://localhost:11434/v1/chat/completions"},
		{KindOpenAI, "https://example.com/api/v1/chat/completions", "https://example.com/api/v1/chat/completions"},
		{KindAnthropic, "", "https://api.anthropic.com/v1/messages"},
		{KindAnthropic, "https://example.com/anthropic", "https://example.com/anthropic/v1/messages"},
		{KindAnthropic, "https://example.com/v1", "https://example.com/v1/messages"},
		{KindAnthropic, "http://192.168.1.20:1234/v1/messages", "http://192.168.1.20:1234/v1/messages"},
	} {
		m, err := Clean(Model{Kind: c.kind, Address: c.address, Model: "m"})
		if err != nil {
			t.Fatal(c.address, err)
		}
		if got, err := Endpoint(m); err != nil || got != c.want {
			t.Fatalf("%s %q gave %q %v", c.kind, c.address, got, err)
		}
	}
}

func TestUnsafeAddressesModelsAndKeysAreRefused(t *testing.T) {
	for _, address := range []string{
		"http://example.com/v1", "http://8.8.8.8", "ftp://example.com", "example.com",
		"https://user:pass@example.com", "https://example.com/v1?key=1", "file:///c:/x",
	} {
		if _, err := Clean(Model{Model: "m", Address: address}); err == nil {
			t.Fatal(address, "was accepted")
		}
	}
	for _, name := range []string{"", "  ", "a\nb"} {
		if _, err := Clean(Model{Model: name}); err == nil {
			t.Fatalf("%q was accepted", name)
		}
	}
	for _, key := range []string{"two words", "line\nbreak", "caf\u00e9"} {
		if _, err := CleanKey(key); err == nil {
			t.Fatalf("%q was accepted", key)
		}
	}
	if Origin("https://A.example.com/v1") != "https://a.example.com" || Origin("http://a.example.com") == Origin("https://a.example.com") {
		t.Fatal("origins")
	}
}

type seen struct {
	path    string
	headers http.Header
	body    map[string]any
}

func serve(t *testing.T, status int, reply string) (*httptest.Server, *seen) {
	t.Helper()
	got := &seen{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.headers = r.URL.Path, r.Header.Clone()
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &got.body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(server.Close)
	return server, got
}

var turns = []Turn{{RoleUser, "make a rule"}}

func ask(t *testing.T, kind, address, key string) (string, error) {
	t.Helper()
	m, err := Clean(Model{Kind: kind, Address: address, Model: "the-model"})
	if err != nil {
		t.Fatal(err)
	}
	return Ask(context.Background(), Client(), m, key, "the rules of the game", turns)
}

func TestTheOpenAIStyleSendsABearerKeyAndReadsTheFirstChoice(t *testing.T) {
	server, got := serve(t, 200, `{"choices":[{"finish_reason":"stop","message":{"content":"done"}}]}`)
	reply, err := ask(t, KindOpenAI, server.URL+"/v1", testKey)
	if err != nil || reply != "done" || got.path != "/v1/chat/completions" || got.headers.Get("Authorization") != "Bearer "+testKey {
		t.Fatal(reply, err, got.path)
	}
	first := got.body["messages"].([]any)[0].(map[string]any)
	if got.body["model"] != "the-model" || first["role"] != "system" || len(got.body) != 2 {
		t.Fatalf("%v", got.body)
	}
}

func TestTheAnthropicStyleSendsItsOwnHeadersAndKeepsOnlyTextBlocks(t *testing.T) {
	server, got := serve(t, 200,
		`{"stop_reason":"end_turn","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"do"},{"type":"text","text":"ne"}]}`)
	reply, err := ask(t, KindAnthropic, server.URL, testKey)
	if err != nil || reply != "done" || got.path != "/v1/messages" {
		t.Fatal(reply, err, got.path)
	}
	if got.headers.Get("x-api-key") != testKey || got.headers.Get("anthropic-version") != compatibleVersion || got.headers.Get("Authorization") != "" {
		t.Fatal(got.headers)
	}
	if got.body["system"] != "the rules of the game" || got.body["max_tokens"] != float64(anthropicReplyTokens) || len(got.body) != 4 {
		t.Fatalf("%v", got.body)
	}
	m, _ := Clean(Model{Kind: KindAnthropic, Model: "x"})
	request, err := Request(context.Background(), m, testKey, "", turns)
	if err != nil || request.Header.Get("anthropic-version") != anthropicVersion {
		t.Fatal(err)
	}
}

func TestAServerWithoutAKeyGetsNoKeyHeader(t *testing.T) {
	server, got := serve(t, 200, `{"choices":[{"message":{"content":[{"type":"text","text":"ok"}]}}]}`)
	reply, err := ask(t, KindOpenAI, server.URL, "")
	if err != nil || reply != "ok" || got.headers.Get("Authorization") != "" {
		t.Fatal(reply, err)
	}
}

func TestProblemsAreExplainedWithoutShowingTheKey(t *testing.T) {
	for _, c := range []struct {
		kind   string
		status int
		reply  string
		want   string
	}{
		{KindOpenAI, 401, `{"error":{"message":"bad key ` + testKey + `"}}`, "refused the API key. It said: bad key your key"},
		{KindAnthropic, 404, `{"type":"error","error":{"type":"not_found_error","message":"model: nope"}}`, "not found. It said: model: nope"},
		{KindOpenAI, 429, `{"error":"slow down"}`, "too many requests. Wait a little and try again. It said: slow down"},
		{KindAnthropic, 529, `<html>`, "had a problem or is busy"},
		{KindAnthropic, 200, `{"stop_reason":"refusal","content":[]}`, "declined"},
		{KindAnthropic, 200, `{"stop_reason":"max_tokens","content":[{"type":"text","text":"{"}]}`, "cut off"},
		{KindAnthropic, 200, `{"stop_reason":"end_turn","content":[]}`, "empty answer"},
		{KindOpenAI, 200, `{"choices":[{"finish_reason":"length","message":{"content":"{"}}]}`, "cut off"},
		{KindOpenAI, 200, `{"choices":[{"message":{"refusal":"no"}}]}`, "declined"},
		{KindOpenAI, 200, `<html>hello</html>`, "not in the expected form"},
	} {
		server, _ := serve(t, c.status, c.reply)
		_, err := ask(t, c.kind, server.URL, testKey)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), testKey) {
			t.Fatalf("%d %s: %v", c.status, c.reply, err)
		}
	}
}

func TestARedirectNeverCarriesTheKeyElsewhere(t *testing.T) {
	other, reached := serve(t, 200, `{}`)
	server := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer server.Close()
	_, err := ask(t, KindAnthropic, server.URL, testKey)
	if err == nil || !strings.Contains(err.Error(), "somewhere else") || reached.path != "" {
		t.Fatal(err, reached.path)
	}
}

func TestCancellingAndUnreachableServersSaySo(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer server.Close()
	defer close(release)
	m, _ := Clean(Model{Address: server.URL, Model: "m"})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	if _, err := Ask(ctx, Client(), m, "", "", turns); err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatal(err)
	}
	m.Address = "http://127.0.0.1:1"
	if _, err := Ask(context.Background(), Client(), m, "", "", turns); err == nil || !strings.Contains(err.Error(), "could not be reached") {
		t.Fatal(err)
	}
	for _, bad := range [][]Turn{nil, {{RoleAssistant, "x"}}, {{RoleUser, " "}}, {{"system", "x"}}} {
		if _, err := Ask(context.Background(), Client(), m, "", "", bad); err == nil {
			t.Fatal(bad)
		}
	}
}
