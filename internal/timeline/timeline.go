// Package timeline flattens a Standard MIDI File into absolute-time MIDI
// messages that can be scheduled for playback.
//
// Timing is derived from the whole file's tempo map, even when only a
// subset of tracks is selected for playback.
package timeline

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/smf"

	"github.com/jason/midi-kit/internal/miditime"
)

// Event is one playable message at an absolute time.
type Event struct {
	At       time.Duration
	AbsTicks int64
	Track    int
	Msg      midi.Message
}

// Timeline is a tempo-correct, merged event stream.
type Timeline struct {
	Events   []Event
	Duration time.Duration // full file length, including unselected tracks
	Tracks   []int         // selected track indexes, ascending
}

// Build flattens the selected tracks of s into one time-ordered stream.
// An empty selection means all tracks. Only messages that can be sent to an
// instrument are included; meta events are used solely for timing.
func Build(s *smf.SMF, selected []int) (*Timeline, error) {
	if len(s.Tracks) == 0 {
		return nil, fmt.Errorf("file has no tracks")
	}
	if len(selected) == 0 {
		selected = make([]int, len(s.Tracks))
		for i := range s.Tracks {
			selected[i] = i
		}
	}

	tm := miditime.New(s)
	tl := &Timeline{}
	seen := map[int]bool{}
	for _, no := range selected {
		if no < 0 || no >= len(s.Tracks) {
			return nil, fmt.Errorf("track %d out of range (file has %d tracks, 0-%d)",
				no, len(s.Tracks), len(s.Tracks)-1)
		}
		if seen[no] {
			continue
		}
		seen[no] = true
		tl.Tracks = append(tl.Tracks, no)
	}
	sort.Ints(tl.Tracks)

	for _, no := range tl.Tracks {
		var absTicks int64
		for _, ev := range s.Tracks[no] {
			absTicks += int64(ev.Delta)
			if !ev.Message.IsPlayable() {
				continue
			}
			tl.Events = append(tl.Events, Event{
				At:       tm.At(absTicks),
				AbsTicks: absTicks,
				Track:    no,
				Msg:      midi.Message(ev.Message.Bytes()),
			})
		}
	}

	// Preserve the encoded order within each track at a tick. For example,
	// bank-select controllers must stay before their program change.
	sort.SliceStable(tl.Events, func(i, j int) bool {
		return tl.Events[i].AbsTicks < tl.Events[j].AbsTicks
	})

	tl.Duration = tm.At(maxTicks(s))
	return tl, nil
}

func maxTicks(s *smf.SMF) int64 {
	var max int64
	for _, track := range s.Tracks {
		var abs int64
		for _, ev := range track {
			abs += int64(ev.Delta)
		}
		if abs > max {
			max = abs
		}
	}
	return max
}

// ParseTracks parses a track selection such as "1,3" or "1-3" against a file
// with n tracks (indexed from 0). An empty spec selects all tracks and returns
// nil.
func ParseTracks(spec string, n int) ([]int, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, nil
	}

	seen := map[int]bool{}
	var out []int
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("empty track number in %q", spec)
		}

		lo, hi := part, part
		if a, b, ok := strings.Cut(part, "-"); ok {
			lo, hi = strings.TrimSpace(a), strings.TrimSpace(b)
		}
		first, err := strconv.Atoi(lo)
		if err != nil {
			return nil, fmt.Errorf("invalid track %q", part)
		}
		last := first
		if hi != lo {
			last, err = strconv.Atoi(hi)
			if err != nil {
				return nil, fmt.Errorf("invalid track range %q", part)
			}
		}
		if last < first {
			return nil, fmt.Errorf("invalid track range %q", part)
		}
		for no := first; no <= last; no++ {
			if no < 0 || no >= n {
				return nil, fmt.Errorf("track %d out of range (file has %d tracks, 0-%d)", no, n, n-1)
			}
			if !seen[no] {
				seen[no] = true
				out = append(out, no)
			}
		}
	}

	sort.Ints(out)
	return out, nil
}

// FormatTracks renders a selection for display.
func FormatTracks(selected []int) string {
	if len(selected) == 0 {
		return "all"
	}
	parts := make([]string, len(selected))
	for i, no := range selected {
		parts[i] = strconv.Itoa(no)
	}
	return strings.Join(parts, ",")
}
