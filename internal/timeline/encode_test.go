package timeline

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/smf"
)

func spacedHex(b []byte) string {
	parts := make([]string, len(b))
	for i, v := range b {
		parts[i] = fmt.Sprintf("%02X", v)
	}
	return strings.Join(parts, " ")
}

// encodeForTest encodes tl at speed and returns the single track's delta times
// and messages.
func encodeForTest(t *testing.T, tl *Timeline, speed float64) (smf.TimeFormat, []uint32, []string) {
	t.Helper()
	var buf bytes.Buffer
	if err := tl.Encode(&buf, speed); err != nil {
		t.Fatalf("Encode: %v", err)
	}
	s, err := smf.ReadFrom(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("reading the encoded file: %v", err)
	}
	if s.Format() != 1 || len(s.Tracks) != 1 {
		t.Fatalf("format = %d with %d tracks, want one track in format 1", s.Format(), len(s.Tracks))
	}
	var deltas []uint32
	var msgs []string
	for _, ev := range s.Tracks[0] {
		deltas = append(deltas, ev.Delta)
		msgs = append(msgs, spacedHex([]byte(ev.Message)))
	}
	return s.TimeFormat, deltas, msgs
}

func TestEncodeWritesTimelineAtFixedTempo(t *testing.T) {
	tl := &Timeline{Events: []Event{
		{At: 0, Msg: midi.NoteOn(0, 60, 100)},
		{At: 500 * time.Millisecond, Msg: midi.NoteOff(0, 60)},
		{At: time.Second, Msg: midi.NoteOn(0, 62, 90)},
	}}
	format, deltas, msgs := encodeForTest(t, tl, 1)

	// 960 ticks per beat at 120 BPM: 1920 ticks per second.
	if got := fmt.Sprint(format); !strings.Contains(got, "960") {
		t.Fatalf("time format = %s, want 960 ticks per beat", got)
	}
	wantDeltas := []uint32{0, 0, 960, 960, 0}
	if fmt.Sprint(deltas) != fmt.Sprint(wantDeltas) {
		t.Fatalf("deltas = %v, want %v", deltas, wantDeltas)
	}
	if msgs[0] != "FF 51 03 07 A1 20" {
		t.Fatalf("first message = %s, want a 120 BPM tempo event", msgs[0])
	}
	for i, want := range []midi.Message{
		midi.NoteOn(0, 60, 100),
		midi.NoteOff(0, 60),
		midi.NoteOn(0, 62, 90),
	} {
		if msgs[i+1] != spacedHex(want) {
			t.Fatalf("message %d = %s, want %s", i, msgs[i+1], spacedHex(want))
		}
	}
	if last := msgs[len(msgs)-1]; last != "FF 2F 00" {
		t.Fatalf("last message = %s, want end of track", last)
	}
}

func TestEncodeScalesEventTimesBySpeed(t *testing.T) {
	tl := &Timeline{Events: []Event{
		{At: 0, Msg: midi.NoteOn(0, 60, 100)},
		{At: 500 * time.Millisecond, Msg: midi.NoteOff(0, 60)},
		{At: time.Second, Msg: midi.NoteOn(0, 62, 90)},
	}}
	_, deltas, _ := encodeForTest(t, tl, 2)
	want := []uint32{0, 0, 480, 480, 0}
	if fmt.Sprint(deltas) != fmt.Sprint(want) {
		t.Fatalf("deltas at speed 2 = %v, want %v", deltas, want)
	}
}

func TestEncodeRoundsToNearestTick(t *testing.T) {
	// One millisecond is 1.92 ticks, which rounds to 2.
	tl := &Timeline{Events: []Event{
		{At: 0, Msg: midi.ControlChange(0, 7, 100)},
		{At: time.Millisecond, Msg: midi.ControlChange(0, 7, 90)},
	}}
	_, deltas, _ := encodeForTest(t, tl, 1)
	if deltas[1] != 0 || deltas[2] != 2 {
		t.Fatalf("deltas = %v, want the second event 2 ticks after the first", deltas)
	}
}

func TestEncodeRejectsUnusableInput(t *testing.T) {
	events := []Event{{At: 0, Msg: midi.NoteOn(0, 60, 100)}}
	for _, speed := range []float64{0, -1, -0.5} {
		if err := (&Timeline{Events: events}).Encode(&bytes.Buffer{}, speed); err == nil {
			t.Fatalf("Encode accepted speed %v", speed)
		}
	}
	if err := (&Timeline{Events: events}).Encode(&bytes.Buffer{}, math.NaN()); err == nil {
		t.Fatal("Encode accepted a NaN speed")
	}
	if err := (&Timeline{}).Encode(&bytes.Buffer{}, 1); err == nil || !strings.Contains(err.Error(), "no events") {
		t.Fatalf("Encode of an empty timeline = %v, want an error about the missing events", err)
	}
}
