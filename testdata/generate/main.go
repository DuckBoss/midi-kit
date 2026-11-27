// Command generate writes testdata/demo.mid, a small four-track file used for
// examples and manual testing. Run it from the project root:
//
//	go run ./testdata/generate
package main

import (
	"fmt"
	"os"

	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/smf"
)

func main() {
	const (
		bpm  = 120.0
		bars = 4
	)
	clock := smf.MetricTicks(480)
	quarter := uint32(clock)
	bar := quarter * 4

	var conductor, piano, bass, strings smf.Track

	conductor.Add(0, smf.MetaTrackSequenceName("Demo Song"))
	conductor.Add(0, smf.MetaMeter(4, 4))
	conductor.Add(0, smf.MetaTempo(bpm))
	conductor.Close(bar * bars)

	// Piano: one chord per bar, slightly detached.
	piano.Add(0, smf.MetaTrackSequenceName("Piano"))
	piano.Add(0, midi.ProgramChange(0, 0)) // Acoustic Grand Piano
	piano.Add(0, midi.ControlChange(0, midi.VolumeMSB, 100))
	chords := [][]uint8{
		{60, 64, 67},     // C major
		{65, 69, 72},     // F major
		{67, 71, 74},     // G major
		{60, 64, 67, 72}, // C major, wider
	}
	var abs uint32
	for i, chord := range chords {
		start := uint32(i) * bar
		for _, key := range chord {
			add(&piano, &abs, start, midi.NoteOn(0, key, 90))
		}
		for _, key := range chord {
			add(&piano, &abs, start+quarter-30, midi.NoteOff(0, key))
		}
	}
	piano.Close(bar*bars - abs)

	// Bass: root notes on beats 1 and 3.
	bass.Add(0, smf.MetaTrackSequenceName("Bass"))
	bass.Add(0, midi.ProgramChange(1, 33)) // Electric Bass (finger)
	roots := []uint8{36, 41, 43, 36}       // C2, F2, G2, C2
	abs = 0
	for i, key := range roots {
		start := uint32(i) * bar
		add(&bass, &abs, start, midi.NoteOn(1, key, 80))
		add(&bass, &abs, start+2*quarter-30, midi.NoteOff(1, key))
		add(&bass, &abs, start+2*quarter, midi.NoteOn(1, key, 80))
		add(&bass, &abs, start+bar-30, midi.NoteOff(1, key))
	}
	bass.Close(bar*bars - abs)

	// Strings: one sustained note per bar.
	strings.Add(0, smf.MetaTrackSequenceName("Strings"))
	strings.Add(0, midi.ProgramChange(2, 48)) // String Ensemble 1
	pads := []uint8{72, 69, 71, 72}           // C5, A4, B4, C5
	abs = 0
	for i, key := range pads {
		start := uint32(i) * bar
		add(&strings, &abs, start, midi.NoteOn(2, key, 70))
		add(&strings, &abs, start+bar-60, midi.NoteOff(2, key))
	}
	strings.Close(bar*bars - abs)

	s := smf.New()
	s.TimeFormat = clock
	for _, tr := range []smf.Track{conductor, piano, bass, strings} {
		if err := s.Add(tr); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	}

	if err := os.MkdirAll("testdata", 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if err := s.WriteFile("testdata/demo.mid"); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Println("wrote testdata/demo.mid")
}

func add(t *smf.Track, last *uint32, at uint32, msgs ...[]byte) {
	if at < *last {
		panic(fmt.Sprintf("events out of order: %d after %d", at, *last))
	}
	t.Add(at-*last, msgs...)
	*last = at
}
