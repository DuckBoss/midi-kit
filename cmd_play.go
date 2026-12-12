package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/urfave/cli/v2"
	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/drivers"

	"github.com/jason/midi-kit/internal/driver"
	"github.com/jason/midi-kit/internal/midifile"
	"github.com/jason/midi-kit/internal/synth"
	"github.com/jason/midi-kit/internal/timeline"
)

// playOptions holds the validated command-line options for play.
type playOptions struct {
	Port    string
	Synth   synth.Options
	Tracks  string
	Speed   float64
	DryRun  bool
	Verbose bool
	Limit   int
	Path    string
}

func playCommand() *cli.Command {
	return &cli.Command{
		Name:      "play",
		Usage:     "play a MIDI file via FluidSynth (Linux) or a MIDI port",
		UsageText: "midi-kit play [flags] <file.mid|directory>",
		ArgsUsage: "<file.mid|directory>",
		Description: `With a MIDI-enabled build on Linux, omitting --port starts FluidSynth and uses
your default audio output.

Normal playback takes one MIDI file and selects all of its tracks by default.
A directory is not played yet: --dry-run lists its top-level .mid and .midi
files in filename order, one playlist entry per file.`,
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "port", Usage: "send to an existing MIDI port by name or number"},
			&cli.StringFlag{Name: "soundfont", Usage: "SoundFont for automatic FluidSynth playback"},
			&cli.StringFlag{Name: "bank-select", Usage: "FluidSynth bank selection (e.g. mma for OSRS)"},
			&cli.StringFlag{Name: "tracks", Usage: "tracks to play, e.g. 1,3 or 1-3 (default: all)"},
			&cli.Float64Flag{Name: "speed", Value: 1.0, Usage: "playback speed multiplier"},
			&cli.BoolFlag{Name: "dry-run", Usage: "print events without sending MIDI; with a directory, list its files", DisableDefaultText: true},
			&cli.BoolFlag{Name: "verbose", Usage: "print every message while playing", DisableDefaultText: true},
			&cli.IntFlag{Name: "limit", Value: 200, Usage: "max events printed by --dry-run, 0 = all"},
		},
		Action: func(c *cli.Context) error {
			if c.NArg() != 1 {
				_ = cli.ShowSubcommandHelp(c)
				return fmt.Errorf("expected exactly one MIDI file (file.mid) or directory")
			}
			opts := playOptions{
				Port: c.String("port"),
				Synth: synth.Options{
					SoundFont:  c.String("soundfont"),
					BankSelect: c.String("bank-select"),
				},
				Tracks:  c.String("tracks"),
				Speed:   c.Float64("speed"),
				DryRun:  c.Bool("dry-run"),
				Verbose: c.Bool("verbose"),
				Limit:   c.Int("limit"),
				Path:    c.Args().First(),
			}
			if err := opts.validate(); err != nil {
				return err
			}
			return cmdPlay(opts)
		},
	}
}

// validate checks the playback options without touching a MIDI file or driver.
func (opts playOptions) validate() error {
	if opts.Speed <= 0 || math.IsNaN(opts.Speed) || math.IsInf(opts.Speed, 0) {
		return fmt.Errorf("--speed must be a positive number")
	}
	if opts.Limit < 0 {
		return fmt.Errorf("--limit must be >= 0")
	}
	if err := opts.Synth.Validate(); err != nil {
		return fmt.Errorf("--bank-select: %w", err)
	}
	if opts.Port != "" && opts.Synth.SoundFont != "" {
		return fmt.Errorf("--soundfont cannot be used with --port")
	}
	if opts.Port != "" && opts.Synth.BankSelect != "" {
		return fmt.Errorf("--bank-select cannot be used with --port")
	}
	return nil
}

func cmdPlay(opts playOptions) error {
	// Resolve the input before any driver or synthesizer check so directories
	// that cannot be read or have no MIDI files fail without touching outputs.
	source, err := resolvePlaySource(opts.Path)
	if err != nil {
		return err
	}
	if source.IsDir {
		if !opts.DryRun {
			return fmt.Errorf("directory playback is not yet supported: %s contains %d MIDI file(s); use --dry-run to list them", source.Path, len(source.Files))
		}
		printPlaylist(source.Files)
		return nil
	}

	if !driver.Active() && !opts.DryRun {
		return errors.New("cannot play: " + driver.Hint())
	}

	s, err := midifile.Read(source.Path)
	if err != nil {
		return err
	}
	selected, err := timeline.ParseTracks(opts.Tracks, len(s.Tracks))
	if err != nil {
		return err
	}
	tl, err := timeline.Build(s, selected)
	if err != nil {
		return err
	}
	if len(tl.Events) == 0 {
		if opts.DryRun {
			fmt.Println("No playable events in the selected tracks.")
			return nil
		}
		return fmt.Errorf("no playable events in the selected tracks")
	}

	if opts.DryRun {
		printTimeline(tl, opts.Limit)
		return nil
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var out drivers.Out
	var managed *synth.Session
	if opts.Port == "" && synth.Supported() {
		managed, err = synth.Start(ctx, opts.Synth)
		if err != nil {
			if ctx.Err() != nil {
				fmt.Println("Stopped.")
				return nil
			}
			return err
		}
		defer managed.Close()
		out = managed.Port

		// Wake the event scheduler if the synthesizer dies during playback.
		playCtx, cancel := context.WithCancelCause(ctx)
		defer cancel(nil)
		go func() {
			select {
			case <-managed.Done():
				cancel(managed.ExitError())
			case <-playCtx.Done():
			}
		}()
		ctx = playCtx
	} else {
		if opts.Synth.SoundFont != "" {
			return fmt.Errorf("--soundfont requires automatic FluidSynth playback on Linux")
		}
		if opts.Synth.BankSelect != "" {
			return fmt.Errorf("--bank-select requires automatic FluidSynth playback on Linux")
		}
		out, err = findOut(opts.Port)
		if err != nil {
			return err
		}
	}
	// gomidi's FindOutPort returns a closed port. Open is safe on an already-open port.
	if err := out.Open(); err != nil {
		return fmt.Errorf("opening MIDI output %q: %w", out.String(), err)
	}
	defer out.Close()

	used := usedChannels(tl.Events)
	interrupted := func() error {
		silence(out, used)
		if cause := context.Cause(ctx); !errors.Is(cause, context.Canceled) {
			return cause
		}
		fmt.Println("\nStopped.")
		return nil
	}
	scope := "all tracks"
	if len(selected) > 0 {
		scope = "tracks " + timeline.FormatTracks(selected)
	}
	destination := out.String()
	if managed != nil {
		destination = "FluidSynth"
	}
	fmt.Printf("Playing %s (%s) on %q — %d events, %s (Ctrl-C to stop)\n",
		opts.Path, scope, destination, len(tl.Events), formatDuration(tl.Duration))

	start := time.Now()
	for _, ev := range tl.Events {
		select {
		case <-ctx.Done():
			return interrupted()
		default:
		}

		target := time.Duration(float64(ev.At) / opts.Speed)
		if wait := time.Until(start.Add(target)); wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return interrupted()
			case <-timer.C:
			}
		}

		if err := out.Send(ev.Msg); err != nil {
			silence(out, used)
			return fmt.Errorf("sending MIDI: %w", err)
		}
		if opts.Verbose {
			fmt.Printf("[%s] track %d  %s\n", ev.At.Round(time.Millisecond), ev.Track, describe(ev.Msg))
		}
	}

	if managed != nil {
		// Allow the private synth to render the last events before we stop it.
		drain := time.NewTimer(250 * time.Millisecond)
		defer drain.Stop()
		select {
		case <-ctx.Done():
			return interrupted()
		case <-drain.C:
		}
	}
	fmt.Printf("Done in %s.\n", time.Since(start).Round(10*time.Millisecond))
	return nil
}

func printTimeline(tl *timeline.Timeline, limit int) {
	fmt.Printf("Selected tracks: %s\n", timeline.FormatTracks(tl.Tracks))
	fmt.Printf("Playable events: %d · duration %s\n\n", len(tl.Events), formatDuration(tl.Duration))

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TIME\tTRK\tMESSAGE")
	n := len(tl.Events)
	if limit > 0 && n > limit {
		n = limit
	}
	for _, ev := range tl.Events[:n] {
		fmt.Fprintf(w, "%7.3fs\t%d\t%s\n", ev.At.Seconds(), ev.Track, describe(ev.Msg))
	}
	w.Flush()
	if n < len(tl.Events) {
		fmt.Printf("… %d more events (use --limit 0 to show all)\n", len(tl.Events)-n)
	}
}

func findOut(spec string) (drivers.Out, error) {
	if spec == "" {
		ports := midi.GetOutPorts()
		switch len(ports) {
		case 0:
			return nil, fmt.Errorf("no MIDI output ports found\n\n%s", driver.Hint())
		case 1:
			return midi.OutPort(ports[0].Number())
		default:
			return nil, fmt.Errorf("multiple MIDI output ports; choose one with --port:\n%s", portList())
		}
	}

	if n, err := strconv.Atoi(spec); err == nil {
		out, err := midi.OutPort(n)
		if err != nil {
			return nil, fmt.Errorf("finding port %d: %w\n%s", n, err, portList())
		}
		return out, nil
	}
	out, err := midi.FindOutPort(spec)
	if err != nil {
		return nil, fmt.Errorf("finding port %q: %w\n%s", spec, err, portList())
	}
	return out, nil
}

func portList() string {
	var b strings.Builder
	b.WriteString("available output ports:\n")
	ports := midi.GetOutPorts()
	if len(ports) == 0 {
		b.WriteString("  (none)\n")
		return b.String()
	}
	for _, p := range ports {
		fmt.Fprintf(&b, "  %2d  %s\n", p.Number(), p.String())
	}
	return b.String()
}

func usedChannels(events []timeline.Event) []uint8 {
	set := map[uint8]bool{}
	for _, ev := range events {
		var ch uint8
		if ev.Msg.GetChannel(&ch) {
			set[ch] = true
		}
	}
	out := make([]uint8, 0, len(set))
	for ch := range set {
		out = append(out, ch)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// silence turns off every sounding note after an interrupted playback.
func silence(out drivers.Out, channels []uint8) {
	for _, ch := range channels {
		_ = out.Send(midi.ControlChange(ch, midi.AllSoundOff, 0))
		_ = out.Send(midi.ControlChange(ch, midi.AllNotesOff, 0))
	}
}
