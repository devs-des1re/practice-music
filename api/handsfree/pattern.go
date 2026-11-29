package handsfree

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

type Hit struct {
	At       time.Time
	Pad      string
	Note     int
	Velocity int
}

const defaultFlam = 45 * time.Millisecond

func (m HitMatch) Matches(h Hit) bool {
	if m.MinVelocity > 0 && h.Velocity < m.MinVelocity {
		return false
	}
	if m.MaxVelocity > 0 && h.Velocity > m.MaxVelocity {
		return false
	}
	if slices.Contains(m.Except, h.Pad) {
		return false
	}
	if len(m.Pads) == 0 && len(m.Notes) == 0 {
		return true
	}
	return slices.Contains(m.Pads, h.Pad) || slices.Contains(m.Notes, h.Note)
}

func (m HitMatch) Describe(label func(string) string) string {
	names := []string{}
	for _, pad := range m.Pads {
		names = append(names, label(pad))
	}
	for _, note := range m.Notes {
		names = append(names, fmt.Sprintf("note %d", note))
	}
	out := strings.Join(names, " or ")
	if out == "" {
		out = "any pad"
	}
	if len(m.Except) > 0 {
		except := []string{}
		for _, pad := range m.Except {
			except = append(except, label(pad))
		}
		out += " except " + strings.Join(except, ", ")
	}
	return out
}

type Match struct {
	Start    int
	End      int
	Velocity int
}

type matcher struct {
	pattern Pattern
	history []Hit
	floor   int
	scale   time.Duration
	label   func(string) string
	deepest int
	reason  string
	budget  int
}

func (m *matcher) span(value float64) time.Duration {
	return time.Duration(value * float64(m.scale))
}

func (m *matcher) flam() time.Duration {
	if m.pattern.FlamMillis > 0 {
		return time.Duration(m.pattern.FlamMillis * float64(time.Millisecond))
	}
	return defaultFlam
}

func (m *matcher) note(step int, reason string, args ...any) {
	depth := len(m.pattern.Steps) - step
	if depth >= m.deepest {
		m.deepest = depth
		m.reason = fmt.Sprintf(reason, args...)
	}
}

func seconds(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}

func (m *matcher) name(step Step) string {
	if len(step.Together) > 0 {
		parts := []string{}
		for _, t := range step.Together {
			parts = append(parts, t.Describe(m.label))
		}
		return strings.Join(parts, " with ")
	}
	return step.Match.Describe(m.label)
}

func (m *matcher) gapProblem(step Step, earlier, later Hit, limit float64) string {
	gap := later.At.Sub(earlier.At)
	if limit > 0 && gap > m.span(limit) {
		return fmt.Sprintf("the gap before %s was %s, the limit is %s", m.label(later.Pad), seconds(gap), seconds(m.span(limit)))
	}
	if step.MinGap > 0 && gap < m.span(step.MinGap) {
		return fmt.Sprintf("%s came %s after the hit before, the shortest allowed is %s", m.label(later.Pad), seconds(gap), seconds(m.span(step.MinGap)))
	}
	return ""
}

func (m *matcher) group(step Step, last int) ([]int, bool) {
	wanted := len(step.Together)
	first := last - wanted + 1
	if first < m.floor {
		return nil, false
	}
	if m.history[last].At.Sub(m.history[first].At) > m.flam() {
		return nil, false
	}
	used := make([]bool, wanted)
	var assign func(at int) bool
	assign = func(at int) bool {
		if at > last {
			return true
		}
		for i, want := range step.Together {
			if !used[i] && want.Matches(m.history[at]) {
				used[i] = true
				if assign(at + 1) {
					return true
				}
				used[i] = false
			}
		}
		return false
	}
	if !assign(first) {
		return nil, false
	}
	run := []int{}
	for at := last; at >= first; at-- {
		run = append(run, at)
	}
	return run, true
}

func (m *matcher) fits(step Step, at int) bool {
	if len(step.Together) > 0 {
		_, ok := m.group(step, at)
		return ok
	}
	return step.Match.Matches(m.history[at])
}

func (m *matcher) run(step Step, index, newest int) ([]int, string) {
	run := []int{newest}
	for at := newest - 1; at >= m.floor; at-- {
		last := m.history[run[len(run)-1]]
		if step.Match.Matches(m.history[at]) {
			if problem := m.gapProblem(step, m.history[at], last, step.Gap); problem != "" {
				return run, problem
			}
			run = append(run, at)
			continue
		}
		if m.pattern.Strict || m.claimedEarlier(index, m.history[at]) || (step.Gap > 0 && last.At.Sub(m.history[at].At) > m.span(step.Gap)) {
			break
		}
	}
	return run, ""
}

func (m *matcher) claimedEarlier(index int, h Hit) bool {
	for previous := index - 1; previous >= 0; previous-- {
		step := m.pattern.Steps[previous]
		if len(step.Together) > 0 {
			if slices.ContainsFunc(step.Together, func(t HitMatch) bool { return t.Matches(h) }) {
				return true
			}
		} else if step.Match.Matches(h) {
			return true
		}
		if !step.Optional {
			break
		}
	}
	return false
}

func (m *matcher) earlier(index, boundary int, later Step, end int) (Match, bool) {
	if index < 0 {
		return m.finish(boundary, end)
	}
	step := m.pattern.Steps[index]
	found := false
	for at := boundary - 1; at >= m.floor; at-- {
		if problem := m.gapProblem(later, m.history[at], m.history[boundary], later.After); problem != "" {
			m.note(index, "%s", problem)
			found = true
			break
		}
		if m.fits(step, at) {
			found = true
			if match, ok := m.step(index, at, end); ok {
				return match, true
			}
			break
		}
		if m.pattern.Strict {
			found = true
			m.note(index, "%s got in the way of a strict pattern", m.label(m.history[at].Pad))
			break
		}
	}
	if !found && !step.Optional {
		m.note(index, "needs %s before that", m.name(step))
	}
	if step.Optional {
		return m.earlier(index-1, boundary, later, end)
	}
	return Match{}, false
}

func (m *matcher) finish(first, end int) (Match, bool) {
	start := m.history[first]
	if m.pattern.Within > 0 {
		if took := m.history[end].At.Sub(start.At); took > m.span(m.pattern.Within) {
			m.note(0, "the whole pattern took %s, the limit is %s", seconds(took), seconds(m.span(m.pattern.Within)))
			return Match{}, false
		}
	}
	if m.pattern.QuietBefore > 0 && first > 0 {
		if quiet := start.At.Sub(m.history[first-1].At); quiet < m.span(m.pattern.QuietBefore) {
			m.note(0, "it needs %s of quiet before it, there was %s", seconds(m.span(m.pattern.QuietBefore)), seconds(quiet))
			return Match{}, false
		}
	}
	return Match{Start: first, End: end, Velocity: m.history[end].Velocity}, true
}

func (m *matcher) step(index, newest, end int) (Match, bool) {
	m.budget--
	if m.budget < 0 {
		return Match{}, false
	}
	step := m.pattern.Steps[index]
	if len(step.Together) > 0 {
		if run, ok := m.group(step, newest); ok {
			return m.earlier(index-1, run[len(run)-1], step, end)
		}
		m.note(index, "needs %s there", m.name(step))
		return Match{}, false
	}
	if !step.Match.Matches(m.history[newest]) {
		m.note(index, "needs %s there, not %s", m.name(step), m.label(m.history[newest].Pad))
		return Match{}, false
	}
	run, broken := m.run(step, index, newest)
	count := len(run)
	for taken := count; taken >= step.Min; taken-- {
		if step.Max > 0 && taken > step.Max {
			continue
		}
		if taken < count && !m.claimedEarlier(index, m.history[run[taken]]) {
			m.note(index, "%s was hit %d times in a row, at most %d are allowed", m.name(step), count, step.Max)
			break
		}
		if match, ok := m.earlier(index-1, run[taken-1], step, end); ok {
			return match, true
		}
	}
	if count < step.Min {
		if broken != "" {
			m.note(index, "%s was hit %d of the %d times needed, because %s", m.name(step), count, step.Min, broken)
		} else {
			m.note(index, "%s was hit %d of the %d times needed", m.name(step), count, step.Min)
		}
	}
	return Match{}, false
}

type PatternResult struct {
	Matched  bool
	Match    Match
	Progress int
	Reason   string
}

func newMatcher(p Pattern, history []Hit, floor int, beat time.Duration, label func(string) string) *matcher {
	scale := time.Millisecond
	if p.Unit == UnitBeats {
		scale = beat
	}
	return &matcher{pattern: p, history: history, floor: floor, scale: scale, label: label, budget: 4000}
}

func MatchPattern(p Pattern, history []Hit, floor int, beat time.Duration, label func(string) string) PatternResult {
	if len(history) == 0 || floor >= len(history) {
		return PatternResult{}
	}
	newest := len(history) - 1
	whole := newMatcher(p, history, floor, beat, label)
	last := len(p.Steps) - 1
	if found, ok := whole.step(last, newest, newest); ok {
		return PatternResult{Matched: true, Match: found, Progress: len(p.Steps)}
	}
	result := PatternResult{}
	if lastStep := p.Steps[last]; len(lastStep.Together) == 0 && lastStep.Match.Matches(history[newest]) {
		result.Reason = whole.reason
	}
	for length := last; length > 0; length-- {
		prefix := p
		prefix.Steps = p.Steps[:length]
		prefix.QuietAfter, prefix.Within = 0, 0
		if len(prefix.Steps[length-1].Together) == 0 {
			steps := slices.Clone(prefix.Steps)
			steps[length-1].Min = 1
			prefix.Steps = steps
		}
		if _, ok := newMatcher(prefix, history, floor, beat, label).step(length-1, newest, newest); ok {
			result.Progress = length
			break
		}
	}
	return result
}
