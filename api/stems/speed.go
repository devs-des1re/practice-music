package stems

import (
	"sync"

	"practice-music/api/persist"
)

const speedBlend = 0.5

type Speeds struct {
	mu    sync.Mutex
	path  string
	rates map[string]float64
}

func LoadSpeeds(path string) *Speeds {
	rates := map[string]float64{}
	if found, err := persist.Load(path, &rates); err != nil || !found || rates == nil {
		rates = map[string]float64{}
	}
	return &Speeds{path: path, rates: rates}
}

func SpeedKey(engine, device string, vocals, drums, drumsOnly bool) string {
	key := engine + " " + device
	if drumsOnly {
		return key + " drums-only"
	}
	if vocals {
		key += " vocals"
	}
	if drums {
		key += " drums"
	}
	return key
}

func (s *Speeds) Estimate(key string, songSeconds float64) (float64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rate, ok := s.rates[key]
	if !ok || rate <= 0 || songSeconds <= 0 {
		return 0, false
	}
	return rate * songSeconds, true
}

func (s *Speeds) Note(key string, tookSeconds, songSeconds float64) error {
	if tookSeconds <= 0 || songSeconds < 5 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rate := tookSeconds / songSeconds
	if before, ok := s.rates[key]; ok && before > 0 {
		rate = before*(1-speedBlend) + rate*speedBlend
	}
	s.rates[key] = rate
	return persist.Save(s.path, s.rates)
}
