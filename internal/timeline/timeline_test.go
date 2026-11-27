package timeline

import (
	"bytes"
	"testing"
	"time"

	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/smf"
)

// newSMF builds a two-track file at 120 BPM, 96 ticks per quarter:
// conductor (tempo) + melody with one quarter note.
func newSMF(t *testing.T) *smf.SMF {
	t.Helper()

	clock := smf.MetricTicks(96)
	var conductor, melody smf.Track

	conductor.Add(0, smf.MetaTrackSequenceName("Conductor"))
	conductor.Add(0, smf.MetaTempo(120))
	conductor.Add(0, smf.MetaMeter(4, 4))
	conductor.Close(0)

	melody.Add(0, smf.MetaTrackSequenceName("Melody"))
	melody.Add(0, midi.ProgramChange(0, 0))
	melody.Add(0, midi.NoteOn(0, 60, 100))
	melody.Add(96, midi.NoteOff(0, 60))
	melody.Close(0)

	s := smf.New()
	s.TimeFormat = clock
	if err := s.Add(conductor); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(melody); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBuildMergesAndOrders(t *testing.T) {
	tl, err := Build(newSMF(t), nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(tl.Tracks) != 2 {
		t.Fatalf("selected tracks = %v, want [0 1]", tl.Tracks)
	}
	if got, want := len(tl.Events), 3; got != want {
		t.Fatalf("events = %d, want %d: %+v", got, want, tl.Events)
	}

	// Program change must come before the note-on at the same tick.
	if got := tl.Events[0].Msg.Type(); got != midi.ProgramChangeMsg {
		t.Fatalf("first event = %s, want program change", tl.Events[0].Msg)
	}
	if got := tl.Events[1].Msg.Type(); got != midi.NoteOnMsg {
		t.Fatalf("second event = %s, want note on", tl.Events[1].Msg)
	}
	if tl.Events[0].At != 0 || tl.Events[1].At != 0 {
		t.Fatalf("expected both events at 0, got %s and %s", tl.Events[0].At, tl.Events[1].At)
	}

	// 96 ticks at 120 BPM (96 ticks/quarter) = 500 ms.
	if got, want := tl.Events[2].At, 500*time.Millisecond; got != want {
		t.Errorf("note-off at %s, want %s", got, want)
	}
	if got, want := tl.Duration, 500*time.Millisecond; got != want {
		t.Errorf("duration = %s, want %s", got, want)
	}
}

func TestBuildSelectionKeepsGlobalTiming(t *testing.T) {
	// Selecting only the conductor track yields no events, but the file
	// duration must still come from the full file.
	tl, err := Build(newSMF(t), []int{0})
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.Events) != 0 {
		t.Fatalf("conductor track should have no playable events, got %+v", tl.Events)
	}
	if got, want := tl.Duration, 500*time.Millisecond; got != want {
		t.Errorf("duration = %s, want %s", got, want)
	}
}

func TestBuildHonorsTempoChanges(t *testing.T) {
	clock := smf.MetricTicks(96)
	var conductor, notes smf.Track

	conductor.Add(0, smf.MetaTempo(120)) // 500 ms/quarter
	conductor.Add(96, smf.MetaTempo(60)) // 1000 ms/quarter
	conductor.Close(96)

	notes.Add(0, midi.NoteOn(0, 60, 100))
	notes.Add(96, midi.NoteOn(0, 64, 100))
	notes.Add(96, midi.NoteOff(0, 64))
	notes.Close(0)

	s := smf.New()
	s.TimeFormat = clock
	if err := s.Add(conductor); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(notes); err != nil {
		t.Fatal(err)
	}

	tl, err := Build(s, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := tl.Events[0].At, time.Duration(0); got != want {
		t.Errorf("first note at %s, want %s", got, want)
	}
	if got, want := tl.Events[1].At, 500*time.Millisecond; got != want {
		t.Errorf("second note at %s, want %s (tempo change ignored?)", got, want)
	}
	if got, want := tl.Events[2].At, 1500*time.Millisecond; got != want {
		t.Errorf("note-off at %s, want %s (selected tracks lost conductor tempo?)", got, want)
	}
	if got, want := tl.Duration, 1500*time.Millisecond; got != want {
		t.Errorf("duration = %s, want %s", got, want)
	}
}

func TestBuildPreservesSameTickTrackOrder(t *testing.T) {
	want := []midi.Message{
		midi.ControlChange(0, 0, 1), // Bank Select MSB before Program Change.
		midi.ProgramChange(0, 10),
		midi.NoteOn(0, 60, 100),
		midi.NoteOff(0, 60),
	}
	var notes smf.Track
	for _, msg := range want {
		notes.Add(0, msg)
	}
	notes.Close(0)

	s := smf.New()
	if err := s.Add(notes); err != nil {
		t.Fatal(err)
	}

	tl, err := Build(s, []int{0, 0})
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.Tracks) != 1 || len(tl.Events) != len(want) {
		t.Fatalf("got tracks %v, %d events; want [0], %d events", tl.Tracks, len(tl.Events), len(want))
	}
	for i, msg := range want {
		if got := tl.Events[i].Msg; !bytes.Equal(got, msg) {
			t.Errorf("event[%d] = %s, want %s", i, got, msg)
		}
	}
}

func TestParseTracks(t *testing.T) {
	tests := []struct {
		spec    string
		n       int
		want    []int
		wantErr bool
	}{
		{"", 4, nil, false},
		{"1,3", 4, []int{1, 3}, false},
		{"1-3", 4, []int{1, 2, 3}, false},
		{"3,1,3", 4, []int{1, 3}, false},
		{" 2 , 0 ", 4, []int{0, 2}, false},
		{"0", 1, []int{0}, false},
		{"4", 4, nil, true},
		{"-1", 4, nil, true},
		{"3-1", 4, nil, true},
		{"a", 4, nil, true},
		{"1,,2", 4, nil, true},
	}
	for _, tt := range tests {
		got, err := ParseTracks(tt.spec, tt.n)
		if tt.wantErr {
			if err == nil {
				t.Errorf("ParseTracks(%q, %d) = %v, want error", tt.spec, tt.n, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseTracks(%q, %d): %v", tt.spec, tt.n, err)
			continue
		}
		if len(got) != len(tt.want) {
			t.Errorf("ParseTracks(%q, %d) = %v, want %v", tt.spec, tt.n, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("ParseTracks(%q, %d) = %v, want %v", tt.spec, tt.n, got, tt.want)
				break
			}
		}
	}
}
