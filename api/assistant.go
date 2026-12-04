package api

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"practice-music/api/assistant"
	"practice-music/api/logger"
	"practice-music/api/persist"
	"practice-music/api/refusal"
	"practice-music/api/secret"
)

const (
	maxAssistantModels = 20
	assistantTimeout   = 5 * time.Minute
	assistantTestLimit = 90 * time.Second
)

type AssistantModel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Address string `json:"address"`
	Model   string `json:"model"`
	HasKey  bool   `json:"hasKey"`
}

type AssistantDocument struct {
	Models     []AssistantModel `json:"models"`
	Chosen     string           `json:"chosen"`
	KeyStorage string           `json:"keyStorage"`
}

type AssistantModelInput struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Address   string `json:"address"`
	Model     string `json:"model"`
	Key       string `json:"key"`
	RemoveKey bool   `json:"removeKey"`
}

type savedModel struct {
	assistant.Model
	Key []byte `json:"key,omitempty"`
}

type assistantFile struct {
	Chosen string       `json:"chosen"`
	Models []savedModel `json:"models"`
}

var helper struct {
	sync.Mutex
	asking sync.Mutex
	cancel context.CancelFunc
}

func assistantPath() string { return filepath.Join(configDir(), "assistant.json") }

func loadAssistantLocked() (assistantFile, error) {
	var file assistantFile
	if _, err := persist.Load(assistantPath(), &file); err != nil {
		logger.Warnf("the AI models were not loaded: %v", err)
		return file, refusal.New("the saved AI models could not be read. The file was left as it is")
	}
	return file, nil
}

func (f assistantFile) find(id string) int {
	return slices.IndexFunc(f.Models, func(m savedModel) bool { return m.ID == id })
}

func (f assistantFile) document() AssistantDocument {
	out := AssistantDocument{Models: []AssistantModel{}, Chosen: f.Chosen, KeyStorage: secret.Description}
	for _, m := range f.Models {
		out.Models = append(out.Models, AssistantModel{
			ID: m.ID, Name: m.Name, Kind: m.Kind, Address: m.Address, Model: m.Model.Model, HasKey: len(m.Key) > 0,
		})
	}
	if f.find(out.Chosen) < 0 {
		out.Chosen = ""
		if len(out.Models) > 0 {
			out.Chosen = out.Models[0].ID
		}
	}
	return out
}

func changeAssistant(change func(*assistantFile) error) (AssistantDocument, error) {
	helper.Lock()
	defer helper.Unlock()
	file, err := loadAssistantLocked()
	if err != nil {
		return file.document(), err
	}
	before := file.keys()
	if err := change(&file); err != nil {
		forgetKeys(file.keys(), before)
		return file.document(), err
	}
	if err := persist.Save(assistantPath(), file); err != nil {
		forgetKeys(file.keys(), before)
		return file.document(), err
	}
	forgetKeys(before, file.keys())
	return file.document(), nil
}

func (f assistantFile) keys() map[string]bool {
	out := map[string]bool{}
	for _, m := range f.Models {
		if len(m.Key) > 0 {
			out[string(m.Key)] = true
		}
	}
	return out
}

func protectOldKeys() {
	helper.Lock()
	file, err := loadAssistantLocked()
	helper.Unlock()
	if err != nil || !slices.ContainsFunc(file.Models, func(m savedModel) bool { return len(m.Key) > 0 && !secret.Protected(m.Key) }) {
		return
	}
	_, err = changeAssistant(func(f *assistantFile) error {
		for i, m := range f.Models {
			if len(m.Key) == 0 || secret.Protected(m.Key) {
				continue
			}
			sealed, err := secret.Seal(m.Key)
			if err != nil {
				return err
			}
			f.Models[i].Key = sealed
		}
		return nil
	})
	if err != nil {
		logger.Warnf("old AI model keys were left unencrypted: %v", err)
		return
	}
	logger.Infof("old AI model keys are now encrypted")
}

func forgetKeys(from, kept map[string]bool) {
	for key := range from {
		if !kept[key] {
			secret.Forget([]byte(key))
		}
	}
}

func AssistantGet() (AssistantDocument, error) {
	boot()
	helper.Lock()
	defer helper.Unlock()
	file, err := loadAssistantLocked()
	return file.document(), err
}

func applyModel(file *assistantFile, input AssistantModelInput) error {
	cleaned, err := assistant.Clean(assistant.Model{
		ID: input.ID, Name: input.Name, Kind: input.Kind, Address: input.Address, Model: input.Model,
	})
	if err != nil {
		return err
	}
	key, err := assistant.CleanKey(input.Key)
	if err != nil {
		return err
	}
	at := file.find(input.ID)
	entry := savedModel{Model: cleaned}
	switch {
	case input.ID != "" && at < 0:
		return refusal.New("that model no longer exists")
	case at < 0:
		if len(file.Models) >= maxAssistantModels {
			return refusal.Errorf("you can save %d models at most", maxAssistantModels)
		}
		if entry.ID, err = newChartID(); err != nil {
			return err
		}
	}
	switch {
	case key != "":
		if entry.Key, err = secret.Seal([]byte(key)); err != nil {
			return refusal.Errorf("the key could not be protected, so it was not saved: %w", err)
		}
	case input.RemoveKey || at < 0 || len(file.Models[at].Key) == 0:
	case assistant.Origin(file.Models[at].Address) != assistant.Origin(entry.Address):
		return refusal.New("the server address changed, so enter the API key again")
	default:
		entry.Key = file.Models[at].Key
	}
	if at < 0 {
		file.Models = append(file.Models, entry)
	} else {
		file.Models[at] = entry
	}
	file.Chosen = entry.ID
	return nil
}

func AssistantSave(input AssistantModelInput) (AssistantDocument, error) {
	boot()
	return changeAssistant(func(file *assistantFile) error { return applyModel(file, input) })
}

func AssistantRemove(id string) (AssistantDocument, error) {
	boot()
	return changeAssistant(func(file *assistantFile) error {
		file.Models = slices.DeleteFunc(file.Models, func(m savedModel) bool { return m.ID == id })
		return nil
	})
}

func AssistantChoose(id string) (AssistantDocument, error) {
	boot()
	return changeAssistant(func(file *assistantFile) error {
		if file.find(id) < 0 {
			return refusal.New("that model no longer exists")
		}
		file.Chosen = id
		return nil
	})
}

func savedAssistant(id string) (assistant.Model, string, error) {
	helper.Lock()
	defer helper.Unlock()
	file, err := loadAssistantLocked()
	if err != nil {
		return assistant.Model{}, "", err
	}
	at := file.find(id)
	if at < 0 {
		return assistant.Model{}, "", refusal.New("add or choose an AI model first")
	}
	entry := file.Models[at]
	model, err := assistant.Clean(entry.Model)
	if err != nil || len(entry.Key) == 0 {
		return model, "", err
	}
	key, err := secret.Open(entry.Key)
	if err != nil {
		logger.Warnf("a saved API key could not be opened: %v", err)
		return model, "", refusal.New("the saved API key cannot be read on this computer. Enter it again")
	}
	return model, string(key), nil
}

func askAssistant(id, system string, turns []assistant.Turn, limit time.Duration) (string, error) {
	model, key, err := savedAssistant(id)
	if err != nil {
		return "", err
	}
	if !helper.asking.TryLock() {
		return "", refusal.New("a request is already waiting for an answer")
	}
	defer helper.asking.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	helper.Lock()
	helper.cancel = cancel
	helper.Unlock()
	defer func() {
		helper.Lock()
		helper.cancel = nil
		helper.Unlock()
	}()
	started := time.Now()
	reply, err := assistant.Ask(ctx, assistant.Client(), model, key, system, turns)
	if err != nil {
		logger.Warnf("an AI request failed after %s", time.Since(started).Round(time.Second))
		return "", err
	}
	logger.Infof("an AI model (%s style) answered after %s", model.Kind, time.Since(started).Round(time.Second))
	return reply, nil
}

func AssistantAsk(id, system string, turns []assistant.Turn) (string, error) {
	boot()
	return askAssistant(id, system, turns, assistantTimeout)
}

func AssistantTest(id string) (string, error) {
	boot()
	reply, err := askAssistant(id, "", []assistant.Turn{{Role: assistant.RoleUser, Text: "Reply with the one word: ready"}}, assistantTestLimit)
	if err != nil {
		return "", err
	}
	if runes := []rune(reply); len(runes) > 80 {
		reply = string(runes[:80])
	}
	return "The model answered: " + reply, nil
}

func AssistantCancel() {
	boot()
	helper.Lock()
	defer helper.Unlock()
	if helper.cancel != nil {
		helper.cancel()
	}
}
