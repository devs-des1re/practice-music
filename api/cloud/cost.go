package cloud

import (
	"math"
	"time"
)

const (
	Cores            = 2
	MemoryMiB        = 4096
	PricesChecked    = "2026-12-04"
	cpuPerCoreSecond = 0.00003942
	memPerGiBSecond  = 0.00000667
	defaultGPU       = "T4"
)

var gpuOrder = []string{"T4", "L4", "A10", "L40S", "A100-40GB", "A100-80GB", "RTX-PRO-6000", "H100", "H200", "B200"}

var gpuPerSecond = map[string]float64{
	"T4": 0.000150, "L4": 0.000206, "A10": 0.000275, "L40S": 0.000553, "A100-40GB": 0.000608,
	"A100-80GB": 0.000747, "RTX-PRO-6000": 0.000942, "H100": 0.001192, "H200": 0.001386, "B200": 0.002081,
}

func GPUs() []string { return append([]string(nil), gpuOrder...) }

func CleanGPU(gpu string) string {
	if _, ok := gpuPerSecond[gpu]; ok {
		return gpu
	}
	return defaultGPU
}

func PerSecond(gpu string) float64 {
	return gpuPerSecond[CleanGPU(gpu)] + Cores*cpuPerCoreSecond + float64(MemoryMiB)/1024*memPerGiBSecond
}

func Cost(gpu string, seconds float64) float64 {
	return math.Max(0, seconds) * PerSecond(gpu)
}

type Usage struct {
	Month   string  `json:"month"`
	Seconds float64 `json:"seconds"`
	Dollars float64 `json:"dollars"`
	Songs   int     `json:"songs"`
}

func monthOf(now time.Time) string { return now.Format("2006-01") }

func (u Usage) In(now time.Time) Usage {
	if u.Month != monthOf(now) {
		return Usage{Month: monthOf(now)}
	}
	return u
}

func (u Usage) Billed(now time.Time, gpu string, seconds float64) Usage {
	out := u.In(now)
	out.Seconds += math.Max(0, seconds)
	out.Dollars += Cost(gpu, seconds)
	return out
}

func (u Usage) Separated(now time.Time) Usage {
	out := u.In(now)
	out.Songs++
	return out
}

func OverLimit(limit, spent float64) bool {
	return limit > 0 && spent >= limit
}

func Guess(songSeconds float64) float64 {
	return 45 + 0.4*math.Max(0, songSeconds)
}
