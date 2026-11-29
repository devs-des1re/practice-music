package api

import (
	"testing"
)

func TestAKeyStaysWithTheServerItWasEnteredFor(t *testing.T) {
	var file assistantFile
	if err := applyModel(&file, AssistantModelInput{Kind: "anthropic", Model: "m", Key: "test-key-one"}); err != nil {
		t.Fatal(err)
	}
	id := file.Models[0].ID
	if file.Chosen != id || len(file.Models[0].Key) == 0 || !file.document().Models[0].HasKey {
		t.Fatalf("%+v", file)
	}
	same := AssistantModelInput{ID: id, Kind: "anthropic", Model: "m2", Name: "Mine"}
	if err := applyModel(&file, same); err != nil || len(file.Models[0].Key) == 0 || file.Models[0].Model.Model != "m2" {
		t.Fatal(err)
	}
	moved := same
	moved.Address = "https://elsewhere.example.com"
	if err := applyModel(&file, moved); err == nil || file.Models[0].Address == moved.Address {
		t.Fatal("the key followed the model to another server")
	}
	moved.RemoveKey = true
	if err := applyModel(&file, moved); err != nil || len(file.Models[0].Key) != 0 {
		t.Fatal(err)
	}
	if err := applyModel(&file, AssistantModelInput{ID: "gone", Model: "m"}); err == nil || len(file.Models) != 1 {
		t.Fatal("a missing model was saved")
	}
}
