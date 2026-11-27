// Package miditime converts SMF ticks to wall-clock time.
//
// It deliberately does its own tempo-map bookkeeping instead of relying on
// smf.SMF.TimeAt: gomidi populates its tempo cache only while reading a file,
// so an SMF built in memory would silently be timed at 120 BPM. Scanning the
// meta events ourselves keeps timing correct in both cases and avoids the
// library's type assertion, which panics on SMPTE time formats.
package miditime

import (
	"sort"
	"time"

	"gitlab.com/gomidi/midi/v2/smf"
)

// Change is one tempo change in the file.
type Change struct {
	Tick int64
	BPM  float64
}

// Map converts ticks to time for one SMF.
type Map struct {
	changes         []Change // sorted by tick, one per tick
	ticksPerQuarter float64
	ticksPerSecond  float64 // non-zero for SMPTE time formats
}

// New scans every track of s for tempo meta events.
func New(s *smf.SMF) *Map {
	m := &Map{ticksPerQuarter: 960}

	switch tf := s.TimeFormat.(type) {
	case smf.MetricTicks:
		m.ticksPerQuarter = float64(tf.Resolution())
	case smf.TimeCode:
		fps := float64(tf.FramesPerSecond)
		if fps == 29 { // 30 drop-frame
			fps = 29.97
		}
		m.ticksPerSecond = fps * float64(tf.SubFrames)
	}

	if m.ticksPerSecond > 0 {
		return m
	}

	for _, track := range s.Tracks {
		var abs int64
		for _, ev := range track {
			abs += int64(ev.Delta)
			var bpm float64
			if ev.Message.GetMetaTempo(&bpm) && bpm > 0 {
				m.changes = append(m.changes, Change{Tick: abs, BPM: bpm})
			}
		}
	}

	sort.SliceStable(m.changes, func(i, j int) bool {
		return m.changes[i].Tick < m.changes[j].Tick
	})
	// If several tracks set a tempo at the same tick, the last one wins.
	dedup := m.changes[:0]
	for _, c := range m.changes {
		if n := len(dedup); n > 0 && dedup[n-1].Tick == c.Tick {
			dedup[n-1] = c
			continue
		}
		dedup = append(dedup, c)
	}
	m.changes = dedup
	return m
}

// At returns the wall-clock time at the given absolute tick.
func (m *Map) At(ticks int64) time.Duration {
	if ticks <= 0 {
		return 0
	}
	if m.ticksPerSecond > 0 {
		return time.Duration(float64(ticks) / m.ticksPerSecond * float64(time.Second))
	}

	const defaultBPM = 120.0
	micros := 0.0
	lastTick := int64(0)
	bpm := defaultBPM

	for _, c := range m.changes {
		if c.Tick >= ticks {
			break
		}
		micros += tickMicros(c.Tick-lastTick, bpm, m.ticksPerQuarter)
		lastTick = c.Tick
		bpm = c.BPM
	}
	micros += tickMicros(ticks-lastTick, bpm, m.ticksPerQuarter)
	return time.Duration(micros) * time.Microsecond
}

// Changes returns the number of tempo changes in the file.
func (m *Map) Changes() int { return len(m.changes) }

// InitialBPM returns the tempo in effect at tick 0.
func (m *Map) InitialBPM() float64 {
	if len(m.changes) > 0 && m.changes[0].Tick == 0 {
		return m.changes[0].BPM
	}
	return 120
}

func tickMicros(ticks int64, bpm, ticksPerQuarter float64) float64 {
	if ticks == 0 || ticksPerQuarter == 0 {
		return 0
	}
	return float64(ticks) * (60_000_000.0 / bpm) / ticksPerQuarter
}
