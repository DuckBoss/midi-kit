package summary

import (
	"testing"
	"time"

	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/smf"
)

func TestFromSMF(t *testing.T) {
	clock := smf.MetricTicks(96)
	var conductor, melody smf.Track

	conductor.Add(0, smf.MetaTrackSequenceName("Conductor"))
	conductor.Add(0, smf.MetaMeter(3, 4))
	conductor.Add(0, smf.MetaTempo(120))
	conductor.Close(0)

	melody.Add(0, smf.MetaTrackSequenceName("Melody"))
	melody.Add(0, midi.ProgramChange(0, 40)) // Violin
	melody.Add(0, midi.NoteOn(0, 60, 100))
	melody.Add(0, midi.NoteOn(0, 64, 100))
	melody.Add(96, midi.NoteOff(0, 60))
	melody.Add(0, midi.NoteOff(0, 64))
	melody.Close(0)

	s := smf.New()
	s.TimeFormat = clock
	if err := s.Add(conductor); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(melody); err != nil {
		t.Fatal(err)
	}

	f := FromSMF("test.mid", s)

	if f.Format != 1 {
		t.Errorf("format = %d, want 1", f.Format)
	}
	if f.NumTracks != 2 {
		t.Errorf("tracks = %d, want 2", f.NumTracks)
	}
	if f.TicksPerBeat != 96 {
		t.Errorf("ticks per beat = %d, want 96", f.TicksPerBeat)
	}
	if f.TimeSignature != "3/4" {
		t.Errorf("time signature = %q, want 3/4", f.TimeSignature)
	}
	if f.TempoBPM != 120 {
		t.Errorf("tempo = %v, want 120", f.TempoBPM)
	}
	if f.TempoChanges != 1 {
		t.Errorf("tempo changes = %d, want 1", f.TempoChanges)
	}
	if f.Duration != 500*time.Millisecond {
		t.Errorf("duration = %s, want 500ms", f.Duration)
	}

	if f.Tracks[0].Name != "Conductor" || f.Tracks[0].HasChannelMsg {
		t.Errorf("conductor track = %+v", f.Tracks[0])
	}
	m := f.Tracks[1]
	if m.Name != "Melody" {
		t.Errorf("track name = %q, want Melody", m.Name)
	}
	if len(m.Channels) != 1 || m.Channels[0] != 0 {
		t.Errorf("channels = %v, want [0]", m.Channels)
	}
	if len(m.Programs) != 1 || m.Programs[0] != 40 {
		t.Errorf("programs = %v, want [40]", m.Programs)
	}
	if m.Notes != 2 {
		t.Errorf("notes = %d, want 2", m.Notes)
	}
	if m.End != 500*time.Millisecond {
		t.Errorf("track end = %s, want 500ms", m.End)
	}
	if got := ProgramName(40); got != "Violin" {
		t.Errorf("ProgramName(40) = %q, want Violin", got)
	}
}
