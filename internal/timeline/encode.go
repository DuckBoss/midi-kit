package timeline

import (
	"errors"
	"fmt"
	"io"
	"math"
	"time"

	"gitlab.com/gomidi/midi/v2/smf"
)

// The encoded file uses a fixed tempo of 120 BPM with 960 ticks per beat, so
// one second is always 1920 ticks, whatever the source file's tempo map or
// time format says.
const (
	encodedBeatsPerMinute = 120
	encodedTicksPerBeat   = 960
	encodedTicksPerSecond = encodedBeatsPerMinute * encodedTicksPerBeat / 60
)

// Encode writes the timeline to w as a one-track Standard MIDI File at a
// fixed tempo. Each event lands at its playback time divided by speed, so a
// synthesizer that plays the file reproduces the timeline.
func (tl *Timeline) Encode(w io.Writer, speed float64) error {
	if speed <= 0 || math.IsNaN(speed) || math.IsInf(speed, 0) {
		return fmt.Errorf("invalid speed %v", speed)
	}
	if len(tl.Events) == 0 {
		return errors.New("timeline has no events")
	}

	var track smf.Track
	track.Add(0, smf.MetaTempo(encodedBeatsPerMinute))
	// Events are time-ordered, and rounding keeps that order, so the deltas
	// below never go negative.
	var previous int64
	for _, ev := range tl.Events {
		tick := encodedTick(ev.At, speed)
		track.Add(uint32(tick-previous), ev.Msg)
		previous = tick
	}
	track.Close(0)
	out := smf.NewSMF1()
	if err := out.Add(track); err != nil {
		return err
	}
	_, err := out.WriteTo(w)
	return err
}

// encodedTick rounds an event time to the nearest tick at the given speed.
func encodedTick(at time.Duration, speed float64) int64 {
	scaled := time.Duration(float64(at) / speed)
	return (scaled.Nanoseconds()*encodedTicksPerSecond + 500_000_000) / 1_000_000_000
}
