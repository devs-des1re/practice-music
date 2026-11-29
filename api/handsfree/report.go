package handsfree

import "time"

func (m *Machine) Report(now time.Time, tone, text string) {
	m.say(now, tone, text)
}

func (m *Machine) Active() bool {
	return len(m.runs) > 0 || len(m.faders) > 0 || len(m.quiet) > 0
}
