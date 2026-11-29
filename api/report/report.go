package report

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxFeedback = 4096
	maxShort    = 160
	maxMessage  = 2000
	maxStack    = 8000
	clientName  = "practicemusic"
)

var (
	ErrBadAddress  = errors.New("the report address is not valid")
	ErrBusy        = errors.New("the report server is busy, try again later")
	ErrTooLong     = errors.New("the note is too long, keep it under 4096 characters")
	ErrNoteNotSent = errors.New("the error was sent, but your note could not be")
)

var (
	urlQuery   = regexp.MustCompile(`([a-z]+://[^\s?()'"]+)\?[^\s():'"]*`)
	secretPair = regexp.MustCompile(`(?i)([a-z_]*(?:token|password|secret|apikey|api_key))=[^\s&"'():]+`)
	userFolder = regexp.MustCompile(`(?i)([\\/]+(?:users|home)[\\/]+)[^\\/\s"':()]+`)
	chromeLine = regexp.MustCompile(`^\s*at (?:(.+?) \()?(.+?):(\d+):(\d+)\)?\s*$`)
	webkitLine = regexp.MustCompile(`^(.*?)@(.+?):(\d+):(\d+)\s*$`)
)

type Crash struct {
	Context string `json:"context"`
	Name    string `json:"name"`
	Message string `json:"message"`
	Stack   string `json:"stack"`
	Page    string `json:"page"`
}

type Info struct {
	Version     string
	Environment string
	OS          string
	Arch        string
	Log         string
}

type Target struct {
	Endpoint string
	Key      string
}

type frame struct {
	Function string `json:"function,omitempty"`
	Filename string `json:"filename"`
	Line     int    `json:"lineno"`
	Column   int    `json:"colno"`
}

func ParseDSN(raw string) (Target, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User.Username() == "" {
		return Target{}, ErrBadAddress
	}
	path := strings.Trim(parsed.Path, "/")
	cut := strings.LastIndex(path, "/")
	project, prefix := path[cut+1:], ""
	if cut >= 0 {
		prefix = "/" + path[:cut]
	}
	if _, err := strconv.ParseUint(project, 10, 64); err != nil {
		return Target{}, ErrBadAddress
	}
	endpoint := parsed.Scheme + "://" + parsed.Host + prefix + "/api/" + project + "/envelope/"
	return Target{Endpoint: endpoint, Key: parsed.User.Username()}, nil
}

func homePattern(home string) *regexp.Regexp {
	trimmed := strings.TrimRight(home, `\/`)
	parts := strings.FieldsFunc(trimmed, func(r rune) bool { return r == '\\' || r == '/' })
	if len(parts) < 2 {
		return nil
	}
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	lead := ""
	if strings.HasPrefix(trimmed, "/") {
		lead = `/+`
	}
	return regexp.MustCompile(`(?i)` + lead + strings.Join(parts, `[\\/]+`) + `($|[^A-Za-z0-9_-])`)
}

func Scrub(text, home string) string {
	if pattern := homePattern(home); pattern != nil {
		text = pattern.ReplaceAllString(text, "~${1}")
	}
	text = userFolder.ReplaceAllString(text, "${1}someone")
	text = urlQuery.ReplaceAllString(text, "${1}")
	return secretPair.ReplaceAllString(text, "${1}=removed")
}

func shorten(text string, limit int) string {
	text = strings.ToValidUTF8(strings.TrimSpace(text), "?")
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}

func Clean(c Crash, home string) Crash {
	tidy := func(text string, limit int) string { return shorten(Scrub(text, home), limit) }
	out := Crash{
		Context: tidy(c.Context, maxShort),
		Name:    tidy(c.Name, maxShort),
		Message: tidy(c.Message, maxMessage),
		Stack:   tidy(c.Stack, maxStack),
		Page:    tidy(c.Page, maxShort),
	}
	if out.Name == "" {
		out.Name = "Error"
	}
	if out.Message == "" {
		out.Message = "No message"
	}
	return out
}

func Describe(c Crash, info Info) string {
	lines := []string{
		"PracticeMusic " + info.Version + " on " + info.OS + " " + info.Arch,
		"Where: " + c.Context + " (page " + c.Page + ")",
		"Error: " + c.Name + ": " + c.Message,
	}
	if c.Stack != "" {
		lines = append(lines, "Stack:", c.Stack)
	}
	return strings.Join(lines, "\n")
}

func frames(stack string) []frame {
	out := []frame{}
	for _, line := range strings.Split(stack, "\n") {
		found := chromeLine.FindStringSubmatch(line)
		if found == nil {
			found = webkitLine.FindStringSubmatch(line)
		}
		if found == nil {
			continue
		}
		row, _ := strconv.Atoi(found[3])
		column, _ := strconv.Atoi(found[4])
		out = append(out, frame{Function: strings.TrimSpace(found[1]), Filename: found[2], Line: row, Column: column})
	}
	slices.Reverse(out)
	return out
}

func NewID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	return hex.EncodeToString(raw[:]), nil
}

func envelope(id, kind string, payload map[string]any, now time.Time) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	head, err := json.Marshal(map[string]any{"event_id": id, "sent_at": now.UTC().Format(time.RFC3339)})
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.Write(head)
	fmt.Fprintf(&out, "\n{\"type\":%q,\"length\":%d,\"content_type\":\"application/json\"}\n", kind, len(body))
	out.Write(body)
	out.WriteByte('\n')
	return out.Bytes(), nil
}

func base(id string, info Info, now time.Time) map[string]any {
	return map[string]any{
		"event_id":    id,
		"timestamp":   now.UTC().Format(time.RFC3339),
		"platform":    "javascript",
		"release":     clientName + "@" + info.Version,
		"environment": info.Environment,
	}
}

func EventEnvelope(id string, c Crash, info Info, now time.Time) ([]byte, error) {
	exception := map[string]any{"type": c.Name, "value": c.Message}
	if found := frames(c.Stack); len(found) > 0 {
		exception["stacktrace"] = map[string]any{"frames": found}
	}
	payload := base(id, info, now)
	payload["level"] = "error"
	payload["transaction"] = c.Page
	payload["tags"] = map[string]string{"where": c.Context, "os": info.OS, "arch": info.Arch}
	payload["contexts"] = map[string]any{"os": map[string]string{"name": info.OS}}
	payload["exception"] = map[string]any{"values": []any{exception}}
	extra := map[string]string{"where": c.Context, "stack": c.Stack}
	if info.Log != "" {
		extra["log"] = info.Log
	}
	payload["extra"] = extra
	return envelope(id, "event", payload, now)
}

func FeedbackEnvelope(id, eventID, note string, info Info, now time.Time) ([]byte, error) {
	payload := base(id, info, now)
	payload["type"] = "feedback"
	payload["contexts"] = map[string]any{"feedback": map[string]string{
		"message":             note,
		"associated_event_id": eventID,
		"source":              clientName,
	}}
	return envelope(id, "feedback", payload, now)
}

func post(ctx context.Context, client *http.Client, target Target, version string, body []byte) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target.Endpoint, bytes.NewReader(body))
	if err != nil {
		return ErrBadAddress
	}
	request.Header.Set("Content-Type", "application/x-sentry-envelope")
	request.Header.Set("User-Agent", clientName+"/"+version)
	request.Header.Set("X-Sentry-Auth", "Sentry sentry_version=7, sentry_client="+clientName+"/"+version+", sentry_key="+target.Key)
	careful := *client
	careful.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := careful.Do(request)
	if err != nil {
		return errors.New("the report server could not be reached")
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<16))
	if response.StatusCode == http.StatusTooManyRequests {
		return ErrBusy
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("the report server did not accept the report (status %d)", response.StatusCode)
	}
	return nil
}

func Submit(ctx context.Context, client *http.Client, target Target, c Crash, note string, info Info, now time.Time) error {
	note = strings.ToValidUTF8(strings.TrimSpace(note), "?")
	if utf8.RuneCountInString(note) > MaxFeedback {
		return ErrTooLong
	}
	eventID, err := NewID()
	if err != nil {
		return err
	}
	body, err := EventEnvelope(eventID, c, info, now)
	if err != nil {
		return err
	}
	if err := post(ctx, client, target, info.Version, body); err != nil {
		return err
	}
	if note == "" {
		return nil
	}
	noteID, err := NewID()
	if err != nil {
		return ErrNoteNotSent
	}
	followUp, err := FeedbackEnvelope(noteID, eventID, note, info, now)
	if err != nil {
		return ErrNoteNotSent
	}
	if err := post(ctx, client, target, info.Version, followUp); err != nil {
		return ErrNoteNotSent
	}
	return nil
}
