package miditime

import (
	"testing"
	"time"

	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/smf"
)

func build(t *testing.T, format smf.TimeFormat, makeTracks func() []smf.Track) *smf.SMF {
	t.Helper()
	s := smf.New()
	s.TimeFormat = format
	for _, tr := range makeTracks() {
		if err := s.Add(tr); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestMetricTicksWithTempoChange(t *testing.T) {
	s := build(t, smf.MetricTicks(96), func() []smf.Track {
		var conductor smf.Track
		conductor.Add(0, smf.MetaTempo(120))
		conductor.Add(96, smf.MetaTempo(60))
		conductor.Close(0)
		return []smf.Track{conductor}
	})

	m := New(s)
	if got, want := m.Changes(), 2; got != want {
		t.Fatalf("changes = %d, want %d", got, want)
	}
	if got, want := m.InitialBPM(), 120.0; got != want {
		t.Errorf("initial BPM = %v, want %v", got, want)
	}
	if got, want := m.At(0), time.Duration(0); got != want {
		t.Errorf("At(0) = %s, want %s", got, want)
	}
	if got, want := m.At(96), 500*time.Millisecond; got != want {
		t.Errorf("At(96) = %s, want %s", got, want)
	}
	if got, want := m.At(192), 1500*time.Millisecond; got != want {
		t.Errorf("At(192) = %s, want %s", got, want)
	}
}

func TestDefaultsTo120BPM(t *testing.T) {
	s := build(t, smf.MetricTicks(480), func() []smf.Track {
		var tr smf.Track
		tr.Add(0, midi.NoteOn(0, 60, 100))
		tr.Close(480)
		return []smf.Track{tr}
	})

	m := New(s)
	if got, want := m.Changes(), 0; got != want {
		t.Fatalf("changes = %d, want %d", got, want)
	}
	if got, want := m.InitialBPM(), 120.0; got != want {
		t.Errorf("initial BPM = %v, want %v", got, want)
	}
	if got, want := m.At(960), time.Second; got != want {
		t.Errorf("At(960) = %s, want %s", got, want)
	}
}

func TestSMPTEDoesNotPanic(t *testing.T) {
	s := build(t, smf.SMPTE24(40), func() []smf.Track {
		var tr smf.Track
		tr.Add(0, midi.NoteOn(0, 60, 100))
		tr.Close(960)
		return []smf.Track{tr}
	})

	m := New(s)
	if got, want := m.At(960), time.Second; got != want {
		t.Errorf("At(960) = %s, want %s", got, want)
	}
}
