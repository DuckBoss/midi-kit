package main

import (
	"fmt"
	"strings"
	"time"

	"gitlab.com/gomidi/midi/v2"

	"github.com/jason/midi-cli/internal/summary"
)

// formatDuration renders a duration as m:ss.t.
func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := d.Round(100 * time.Millisecond)
	min := int(total / time.Minute)
	sec := total.Seconds() - float64(min*60)
	return fmt.Sprintf("%d:%04.1f", min, sec)
}

// formatLabel explains an SMF format number.
func formatLabel(format uint16) string {
	switch format {
	case 0:
		return "0 (single track)"
	case 1:
		return "1 (multi-track, synchronous)"
	case 2:
		return "2 (independent sequences)"
	default:
		return fmt.Sprintf("%d (unknown)", format)
	}
}

// formatChannels renders 0-based channels as a 1-based list.
func formatChannels(channels []uint8) string {
	if len(channels) == 0 {
		return "—"
	}
	parts := make([]string, len(channels))
	for i, ch := range channels {
		parts[i] = fmt.Sprintf("%d", int(ch)+1)
	}
	return strings.Join(parts, ",")
}

// formatPrograms renders the General MIDI names of a track's programs.
func formatPrograms(programs []uint8) string {
	if len(programs) == 0 {
		return "—"
	}
	s := fmt.Sprintf("%d %s", programs[0], summary.ProgramName(programs[0]))
	if len(programs) > 1 {
		s += fmt.Sprintf(" (+%d)", len(programs)-1)
	}
	return s
}

// describe renders a MIDI message for humans, using 1-based channels.
func describe(m midi.Message) string {
	var ch, key, vel, cc, val, prog uint8
	switch {
	case m.GetNoteStart(&ch, &key, &vel):
		return fmt.Sprintf("note on   ch %2d  %-4s vel %d", ch+1, midi.Note(key), vel)
	case m.GetNoteEnd(&ch, &key):
		return fmt.Sprintf("note off  ch %2d  %-4s", ch+1, midi.Note(key))
	case m.GetProgramChange(&ch, &prog):
		return fmt.Sprintf("program   ch %2d  %d %s", ch+1, prog, summary.ProgramName(prog))
	case m.GetControlChange(&ch, &cc, &val):
		name := midi.ControlChangeName[cc]
		if name == "" {
			name = "controller"
		}
		return fmt.Sprintf("cc        ch %2d  %d (%s) = %d", ch+1, cc, name, val)
	case m.GetPitchBend(&ch, nil, nil):
		return fmt.Sprintf("pitchbend ch %2d  %s", ch+1, m.String())
	case m.GetSysEx(nil):
		return "sysex"
	default:
		return m.String()
	}
}
