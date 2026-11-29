package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"practice-music/api/refusal"
)

const (
	KindOpenAI    = "openai"
	KindAnthropic = "anthropic"

	RoleUser      = "user"
	RoleAssistant = "assistant"

	anthropicHost        = "api.anthropic.com"
	anthropicVersion     = "2026-10-21"
	compatibleVersion    = "2023-06-01"
	anthropicReplyTokens = 16000

	maxName         = 60
	maxModelName    = 200
	maxAddress      = 500
	maxKey          = 2000
	maxTurns        = 12
	maxSentBytes    = 600 << 10
	maxReplyBytes   = 4 << 20
	maxServerReason = 300
)

type Model struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Address string `json:"address"`
	Model   string `json:"model"`
}

type Turn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

func DefaultAddress(kind string) string {
	if kind == KindAnthropic {
		return "https://" + anthropicHost
	}
	return "https://api.openai.com/v1"
}

func clipped(text string, limit int) string {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}

func localHost(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func parseAddress(address string) (*url.URL, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, refusal.New("the server address must start with https:// or http://")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, refusal.New("the server address cannot hold a user name, a question mark or a #")
	}
	if parsed.Scheme == "http" && !localHost(parsed.Hostname()) {
		return nil, refusal.New(
			"use https for a server on the internet, so your key and rules are not sent unprotected. http works for this computer or your own network")
	}
	return parsed, nil
}

func Clean(m Model) (Model, error) {
	if m.Kind != KindAnthropic {
		m.Kind = KindOpenAI
	}
	m.Model = strings.TrimSpace(m.Model)
	if m.Model == "" || len(m.Model) > maxModelName || strings.ContainsFunc(m.Model, unicode.IsControl) {
		return m, refusal.New("enter the model ID exactly as the server names it")
	}
	if m.Name = clipped(m.Name, maxName); m.Name == "" {
		m.Name = clipped(m.Model, maxName)
	}
	m.Address = strings.TrimRight(strings.TrimSpace(m.Address), "/")
	if m.Address == "" {
		m.Address = DefaultAddress(m.Kind)
	}
	if len(m.Address) > maxAddress {
		return m, refusal.New("the server address is too long")
	}
	if _, err := parseAddress(m.Address); err != nil {
		return m, err
	}
	return m, nil
}

func CleanKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if len(key) > maxKey || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return "", refusal.New("that does not look like an API key")
	}
	return key, nil
}

func Origin(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Scheme + "://" + parsed.Host)
}

func Endpoint(m Model) (string, error) {
	parsed, err := parseAddress(m.Address)
	if err != nil {
		return "", err
	}
	path := strings.TrimRight(parsed.Path, "/")
	switch {
	case m.Kind != KindAnthropic:
		if !strings.HasSuffix(path, "/chat/completions") {
			path += "/chat/completions"
		}
	case strings.HasSuffix(path, "/messages"):
	case strings.HasSuffix(path, "/v1"):
		path += "/messages"
	default:
		path += "/v1/messages"
	}
	parsed.Path, parsed.RawPath = path, ""
	return parsed.String(), nil
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func checkTurns(system string, turns []Turn) error {
	if len(turns) == 0 || len(turns) > maxTurns || turns[0].Role != RoleUser || turns[len(turns)-1].Role != RoleUser {
		return refusal.New("there is nothing to ask")
	}
	size := len(system)
	for _, turn := range turns {
		if (turn.Role != RoleUser && turn.Role != RoleAssistant) || strings.TrimSpace(turn.Text) == "" {
			return refusal.New("there is nothing to ask")
		}
		size += len(turn.Text)
	}
	if size > maxSentBytes {
		return refusal.New("that is too much to send. Turn off sending your current rules, or shorten the request")
	}
	return nil
}

func Request(ctx context.Context, m Model, key, system string, turns []Turn) (*http.Request, error) {
	if err := checkTurns(system, turns); err != nil {
		return nil, err
	}
	target, err := Endpoint(m)
	if err != nil {
		return nil, err
	}
	messages := []message{}
	for _, turn := range turns {
		messages = append(messages, message{turn.Role, turn.Text})
	}
	var body any
	if m.Kind == KindAnthropic {
		body = struct {
			Model     string    `json:"model"`
			MaxTokens int       `json:"max_tokens"`
			System    string    `json:"system,omitempty"`
			Messages  []message `json:"messages"`
		}{m.Model, anthropicReplyTokens, system, messages}
	} else {
		if system != "" {
			messages = slices.Insert(messages, 0, message{"system", system})
		}
		body = struct {
			Model    string    `json:"model"`
			Messages []message `json:"messages"`
		}{m.Model, messages}
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(data))
	if err != nil {
		return nil, refusal.New("the server address is not usable")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "PracticeMusic")
	if m.Kind == KindAnthropic {
		version := compatibleVersion
		if strings.EqualFold(request.URL.Hostname(), anthropicHost) {
			version = anthropicVersion
		}
		request.Header.Set("anthropic-version", version)
		if key != "" {
			request.Header.Set("x-api-key", key)
		}
	} else if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	return request, nil
}

func serverReason(data []byte, key string) string {
	var found struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(data, &found) != nil {
		return ""
	}
	reason := found.Message
	var nested struct {
		Message string `json:"message"`
	}
	var plain string
	if json.Unmarshal(found.Error, &nested) == nil && nested.Message != "" {
		reason = nested.Message
	} else if json.Unmarshal(found.Error, &plain) == nil && plain != "" {
		reason = plain
	}
	if key != "" {
		reason = strings.ReplaceAll(reason, key, "your key")
	}
	return clipped(strings.Join(strings.Fields(reason), " "), maxServerReason)
}

func statusError(status int, data []byte, key string) error {
	var text string
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		text = "the server refused the API key"
	case status == http.StatusNotFound:
		text = "the server address or the model ID was not found"
	case status == http.StatusTooManyRequests:
		text = "the server says there have been too many requests. Wait a little and try again"
	case status >= 300 && status < 400:
		text = "the server tried to send the request somewhere else. Enter its final address"
	case status >= 500:
		text = "the AI server had a problem or is busy. Try again shortly"
	default:
		text = "the server did not accept the request"
	}
	if reason := serverReason(data, key); reason != "" {
		return refusal.Errorf("%s. It said: %s", text, reason)
	}
	return refusal.New(text)
}

var (
	errUnreadable = refusal.New("the server's answer was not in the expected form. Check the type and the server address")
	errCutOff     = refusal.New("the answer was cut off because it was too long. Ask for fewer rules at once")
	errDeclined   = refusal.New("the model declined to answer that request")
	errEmpty      = refusal.New("the model sent an empty answer")
)

func replyText(kind string, data []byte) (string, error) {
	var text strings.Builder
	if kind == KindAnthropic {
		var reply struct {
			StopReason string `json:"stop_reason"`
			Content    []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(data, &reply) != nil || (reply.Content == nil && reply.StopReason == "") {
			return "", errUnreadable
		}
		switch reply.StopReason {
		case "refusal":
			return "", errDeclined
		case "max_tokens", "model_context_window_exceeded":
			return "", errCutOff
		}
		for _, block := range reply.Content {
			if block.Type == "text" {
				text.WriteString(block.Text)
			}
		}
	} else {
		var reply struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Message      struct {
					Content json.RawMessage `json:"content"`
					Refusal string          `json:"refusal"`
				} `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal(data, &reply) != nil || len(reply.Choices) == 0 {
			return "", errUnreadable
		}
		choice := reply.Choices[0]
		switch {
		case choice.FinishReason == "content_filter" || choice.Message.Refusal != "":
			return "", errDeclined
		case choice.FinishReason == "length":
			return "", errCutOff
		}
		var plain string
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(choice.Message.Content, &plain) == nil {
			text.WriteString(plain)
		} else if json.Unmarshal(choice.Message.Content, &parts) == nil {
			for _, part := range parts {
				if part.Type == "text" {
					text.WriteString(part.Text)
				}
			}
		}
	}
	if strings.TrimSpace(text.String()) == "" {
		return "", errEmpty
	}
	return text.String(), nil
}

func Client() *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       10 * time.Minute,
	}
}

func Ask(ctx context.Context, client *http.Client, m Model, key, system string, turns []Turn) (string, error) {
	request, err := Request(ctx, m, key, system, turns)
	if err != nil {
		return "", err
	}
	response, err := client.Do(request)
	if err != nil {
		return "", reachError(ctx, err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxReplyBytes+1))
	if err != nil {
		return "", reachError(ctx, err)
	}
	if response.StatusCode != http.StatusOK {
		return "", statusError(response.StatusCode, data, key)
	}
	if len(data) > maxReplyBytes {
		return "", errUnreadable
	}
	return replyText(m.Kind, data)
}

func reachError(ctx context.Context, cause error) error {
	var timeout interface{ Timeout() bool }
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return refusal.New("the request was cancelled")
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || (errors.As(cause, &timeout) && timeout.Timeout()):
		return refusal.New("the model took too long to answer")
	default:
		return refusal.New("the AI server could not be reached. Check the address and that the server is running")
	}
}
