package main

import (
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/urfave/cli/v2"

	"github.com/jason/midi-kit/internal/summary"
)

func tracksCommand() *cli.Command {
	return &cli.Command{
		Name:      "tracks",
		Usage:     "show a per-track table",
		UsageText: "midi-kit tracks <file.mid>",
		ArgsUsage: "<file.mid>",
		Action: func(c *cli.Context) error {
			if c.NArg() != 1 {
				_ = cli.ShowSubcommandHelp(c)
				return fmt.Errorf("expected exactly one MIDI file")
			}
			return cmdTracks(c.Args().First())
		},
	}
}

func cmdTracks(path string) error {
	f, err := summary.Load(path)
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
