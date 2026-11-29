package api

import (
	"practice-music/api/handsfree"
	"practice-music/api/refusal"
)

func trainerHit(handsfree.Event) {}

func trainerTransport(string) {}

func trainerSwitch(bool) error { return refusal.New("the drum trainer is not ready yet") }

func trainerAccuracy() float64 { return 0 }
