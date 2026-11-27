// Package summary extracts human-facing facts from a Standard MIDI File:
// header information and a per-track digest.
package summary

import (
	"strconv"
	"time"

	"gitlab.com/gomidi/midi/v2/gm"
	"gitlab.com/gomidi/midi/v2/smf"

	"github.com/jason/midi-cli/internal/midifile"
	"github.com/jason/midi-cli/internal/miditime"
)

// Track is a digest of one SMF track.
type Track struct {
	Index         int
	Name          string
	Channels      []uint8 // 0-based channels used, sorted, unique
	Programs      []uint8 // programs set, in order of first appearance
	Notes         int     // note-on events with velocity > 0
	Events        int     // all events, including meta events
	EndTicks      int64
	End           time.Duration
	HasChannelMsg bool // whether any channel message appears at all
}

// File is a digest of an SMF.
type File struct {
	Path          string
	Format        uint16
	NumTracks     int
	TimeFormat    string
	TicksPerBeat  uint16 // 0 for SMPTE time formats
	Duration      time.Duration
	TempoBPM      float64
	TempoChanges  int
	TimeSignature string
	Tracks        []Track
}

// Load reads and summarizes the MIDI file at path.
func Load(path string) (*File, error) {
	s, err := midifile.Read(path)
	if err != nil {
		return nil, err
	}
	return FromSMF(path, s), nil
}

// FromSMF summarizes an already-parsed SMF.
func FromSMF(path string, s *smf.SMF) *File {
	tm := miditime.New(s)

	f := &File{
		Path:          path,
		Format:        s.Format(),
		NumTracks:     len(s.Tracks),
		TimeFormat:    s.TimeFormat.String(),
		TempoBPM:      tm.InitialBPM(),
		TempoChanges:  tm.Changes(),
		TimeSignature: "—",
	}
	if mt, ok := s.TimeFormat.(smf.MetricTicks); ok {
		f.TicksPerBeat = mt.Resolution()
	}

	var maxEndTicks int64
	for i, track := range s.Tracks {
		t := Track{Index: i, Events: len(track)}
		channels := map[uint8]bool{}
		programs := map[uint8]bool{}
		var absTicks int64

		for _, ev := range track {
			absTicks += int64(ev.Delta)
			msg := ev.Message

			var name string
			switch {
			case msg.GetMetaTrackName(&name):
				if t.Name == "" {
					t.Name = name
				}
			case msg.GetMetaInstrument(&name):
				if t.Name == "" {
					t.Name = name
				}
			}

			var num, denom uint8
			if msg.GetMetaMeter(&num, &denom) && f.TimeSignature == "—" {
				f.TimeSignature = strconv.Itoa(int(num)) + "/" + strconv.Itoa(int(denom))
			}

			if msg.GetNoteStart(nil, nil, nil) {
				t.Notes++
			}
			var ch, prog uint8
			if msg.GetChannel(&ch) {
				channels[ch] = true
				t.HasChannelMsg = true
			}
			if msg.GetProgramChange(&ch, &prog) && !programs[prog] {
				programs[prog] = true
				t.Programs = append(t.Programs, prog)
			}
		}

		t.EndTicks = absTicks
		t.End = tm.At(absTicks)
		for ch := range channels {
			t.Channels = append(t.Channels, ch)
		}
		sortBytes(t.Channels)

		if t.Name == "" {
			if t.HasChannelMsg {
				t.Name = "Track " + strconv.Itoa(i)
			} else {
				t.Name = "Conductor"
			}
		}
		if absTicks > maxEndTicks {
			maxEndTicks = absTicks
		}
		f.Tracks = append(f.Tracks, t)
	}

	f.Duration = tm.At(maxEndTicks)
	return f
}

// ProgramName returns a General MIDI instrument name for a program number.
func ProgramName(program uint8) string {
	return gm.Instr(program).String()
}

func sortBytes(s []uint8) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
