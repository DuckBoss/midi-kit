package main

import (
	"flag"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/jason/midi-cli/internal/summary"
)

func cmdInfo(args []string) error {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: midi-cli info <file.mid>")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return fmt.Errorf("expected exactly one MIDI file")
	}

	f, err := summary.Load(fs.Arg(0))
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "File\t%s\n", f.Path)
	fmt.Fprintf(w, "Format\t%s\n", formatLabel(f.Format))
	fmt.Fprintf(w, "Tracks\t%d\n", f.NumTracks)
	if f.TicksPerBeat > 0 {
		fmt.Fprintf(w, "Division\t%d ticks per quarter note\n", f.TicksPerBeat)
	} else {
		fmt.Fprintf(w, "Division\t%s\n", f.TimeFormat)
	}
	fmt.Fprintf(w, "Duration\t%s\n", formatDuration(f.Duration))

	tempo := fmt.Sprintf("%.1f BPM", f.TempoBPM)
	if f.TempoChanges > 1 {
		tempo += fmt.Sprintf(" (%d tempo changes)", f.TempoChanges)
	}
	fmt.Fprintf(w, "Tempo\t%s\n", tempo)
	fmt.Fprintf(w, "Time signature\t%s\n", f.TimeSignature)
	return w.Flush()
}
