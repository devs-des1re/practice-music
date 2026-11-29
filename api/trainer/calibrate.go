package trainer

import (
	"math"
	"slices"

	"practice-music/api/refusal"
)

const (
	CalibrationCountIn = 4
	CalibrationBeats   = 16
	CalibrationBpm     = 90.0

	calibrationNeeded  = 10
	calibrationReach   = 0.4
	calibrationFloorMs = 15.0
	calibrationUneven  = 35.0
	madToDeviation     = 1.4826
)

type Calibration struct {
	OffsetMs float64 `json:"offsetMs"`
	SpreadMs float64 `json:"spreadMs"`
	Used     int     `json:"used"`
}

func CalibrationOffset(clickBeat, msPerBeat float64) (int, float64, bool) {
	nearest := math.Round(clickBeat)
	offset := clickBeat - nearest
	beat := int(nearest)
	if beat < CalibrationCountIn || beat >= CalibrationCountIn+CalibrationBeats || math.Abs(offset) > calibrationReach {
		return 0, 0, false
	}
	return beat, offset * msPerBeat, true
}

func median(values []float64) float64 {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

func deviation(values []float64, centre float64) float64 {
	gaps := make([]float64, len(values))
	for i, v := range values {
		gaps[i] = math.Abs(v - centre)
	}
	return median(gaps)
}

func Calibrate(offsets []float64) (Calibration, error) {
	if len(offsets) < calibrationNeeded {
		return Calibration{}, refusal.Errorf(
			"only %d of your hits landed near a click, at least %d are needed", len(offsets), calibrationNeeded)
	}
	centre := median(offsets)
	limit := max(calibrationFloorMs, 3*deviation(offsets, centre))
	kept := []float64{}
	for _, v := range offsets {
		if math.Abs(v-centre) <= limit {
			kept = append(kept, v)
		}
	}
	if len(kept) < calibrationNeeded {
		return Calibration{}, refusal.New("too many hits were far from the others, try again")
	}
	centre = median(kept)
	spread := deviation(kept, centre) * madToDeviation
	if spread > calibrationUneven {
		return Calibration{}, refusal.Errorf(
			"your hits varied too much to measure (about %.0f ms either way), try again and relax", spread)
	}
	return Calibration{OffsetMs: math.Round(centre), SpreadMs: math.Round(spread), Used: len(kept)}, nil
}
