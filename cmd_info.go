package main

import (
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/urfave/cli/v2"

	"github.com/jason/midi-cli/internal/summary"
)

func infoCommand() *cli.Command {
	return &cli.Command{
		Name:      "info",
		Usage:     "show file header, tempo and duration",
		UsageText: "midi-cli info <file.mid>",
		ArgsUsage: "<file.mid>",
		Action: func(c *cli.Context) error {
			if c.NArg() != 1 {
				_ = cli.ShowSubcommandHelp(c)
				return fmt.Errorf("expected exactly one MIDI file")
			}
			return cmdInfo(c.Args().First())
		},
	}
}

func cmdInfo(path string) error {
	f, err := summary.Load(path)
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
