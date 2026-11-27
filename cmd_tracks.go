package main

import (
	"flag"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/jason/midi-cli/internal/summary"
)

func cmdTracks(args []string) error {
	fs := flag.NewFlagSet("tracks", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: midi-cli tracks <file.mid>")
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
	fmt.Fprintln(w, "#\tNAME\tCHANNELS\tPROGRAMS\tNOTES\tEVENTS\tEND")
	for _, t := range f.Tracks {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%d\t%d\t%s\n",
			t.Index, t.Name, formatChannels(t.Channels), formatPrograms(t.Programs),
			t.Notes, t.Events, formatDuration(t.End))
	}
	if err := w.Flush(); err != nil {
		return err
	}

	fmt.Printf("\n%s · %d tracks · %s\n", formatLabel(f.Format), f.NumTracks, formatDuration(f.Duration))
	if f.Format == 0 {
		fmt.Println("Format 0 stores every channel in one track; --tracks cannot separate instruments.")
	}
	return nil
}
