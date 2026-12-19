package main

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	Output  string
}

func playCommand() *cli.Command {
	return &cli.Command{
		Name:      "play",
		Usage:     "play a MIDI file or directory via FluidSynth (Linux) or a MIDI port",
		UsageText: "midi-kit play [flags] <file.mid|directory>",
		ArgsUsage: "<file.mid|directory>",
		Description: `With a MIDI-enabled build on Linux, omitting --port starts FluidSynth and uses
your default audio output.

A directory queues its top-level .mid and .midi files in filename order and
plays each file completely before the next. Options such as --tracks, --speed
and --limit apply to every file.

With --output, FluidSynth writes the audio to a file instead of playing it
aloud. Pass a file name (the extension picks the format, such as .wav or
.flac) or - for a WAV stream on stdout that other programs can read. The
status lines go to stderr. A single file is rendered as fast as your
computer allows; the stdout stream and directories take as long as playback:

  midi-kit play --tracks 3 --soundfont sf.sf2 --output song.wav song.mid
  midi-kit play --tracks 3 --soundfont sf.sf2 --output - song.mid | ffmpeg -i - song.mp3
`, Flags: []cli.Flag{
			&cli.StringFlag{Name: "port", Usage: "send to an existing MIDI port by name or number"},
			&cli.StringFlag{Name: "soundfont", Usage: "SoundFont for automatic FluidSynth playback"},
			&cli.StringFlag{Name: "bank-select", Usage: "FluidSynth bank selection (e.g. mma for OSRS)"},
			&cli.StringFlag{Name: "tracks", Usage: "tracks to play, e.g. 1,3 or 1-3 (default: all)"},
			&cli.Float64Flag{Name: "speed", Value: 1.0, Usage: "playback speed multiplier"},
			&cli.BoolFlag{Name: "dry-run", Usage: "print events without sending MIDI; previews every playlist file", DisableDefaultText: true},
			&cli.BoolFlag{Name: "verbose", Usage: "print every message while playing", DisableDefaultText: true},
			&cli.IntFlag{Name: "limit", Value: 200, Usage: "max events printed by --dry-run, 0 = all"},
			&cli.StringFlag{Name: "output", Usage: "write the audio to PATH (.wav, .flac, ...) as fast as possible instead of playing it; - writes a WAV stream to stdout in real time"},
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
				Output:  c.String("output"),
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
	if opts.Port != "" && opts.Output != "" {
		return fmt.Errorf("--output cannot be used with --port")
	}
	if opts.DryRun && opts.Output != "" {
		return fmt.Errorf("--output cannot be used with --dry-run, which produces no audio")
	}
	if opts.Output != "" && (!synth.Supported() || !driver.Active()) {
		return fmt.Errorf("--output requires automatic FluidSynth playback, which needs a MIDI-enabled build on Linux")
	}
	if opts.Output == "-" && stdoutIsTerminal() {
		return fmt.Errorf("--output - writes audio to stdout, but stdout is a terminal; pipe it into ffmpeg or another player, redirect it to a file, or name a file with --output")
	}
	return nil
}

// statusWriter returns the stream for the status lines of play. With --output,
// stdout carries audio only, so the lines go to stderr.
func (opts playOptions) statusWriter() io.Writer {
	if opts.Output != "" {
		return os.Stderr
	}
	return os.Stdout
}

// errPlaylistStopped marks playback interrupted by an intentional cancel;
// stopError reports it once. Unexpected synthesizer exits return their cause.
var errPlaylistStopped = errors.New("playlist stopped")

func cmdPlay(opts playOptions) error {
	// Resolve the input before any driver or synthesizer check so directories
	// that cannot be read or have no MIDI files fail without touching outputs.
	source, err := resolvePlaySource(opts.Path)
	if err != nil {
		return err
	}

	files := source.Files
	if !source.IsDir {
		files = []string{source.Path}
	}
	if opts.DryRun {
		return previewPlaylist(files, source.IsDir, opts)
	}
	if rendersOffline(opts.Output, source.IsDir) {
		return renderFile(source.Path, opts)
	}
	return playPlaylist(files, source.IsDir, opts)
}

// rendersOffline reports whether play renders the output file directly
// instead of capturing real-time playback. Only a single MIDI file with an
// output file name qualifies: the stdout stream must arrive as it is played,
// and a directory is more than one MIDI file.
// renderOptions names the output in the options FluidSynth renders to.
func renderOptions(opts playOptions) synth.Options {
	synthOptions := opts.Synth
	synthOptions.Output = opts.Output
	return synthOptions
}

func rendersOffline(output string, playlist bool) bool {
	return output != "" && output != "-" && !playlist
}

// renderFile renders one file to opts.Output without playing it in real time.
// A render that is interrupted leaves no output file behind.
func renderFile(path string, opts playOptions) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tl, selected, err := prepareTimeline(path, opts.Tracks, false)
	if err != nil {
		return err
	}
	if len(tl.Events) == 0 {
		return errors.New("no playable events in the selected tracks")
	}
	scope := "all tracks"
	if len(selected) > 0 {
		scope = "tracks " + timeline.FormatTracks(selected)
	}
	status := opts.statusWriter()
	fmt.Fprintf(status, "Rendering %s (%s) to %q — %d events, %s (Ctrl-C to stop)\n",
		path, scope, opts.Output, len(tl.Events), formatDuration(tl.Duration))

	start := time.Now()
	if err := synth.Render(ctx, renderOptions(opts), tl, opts.Speed); err != nil {
		// Only an interrupt is reported as a stop; a failed render keeps
		// its cause.
		if ctx.Err() == nil {
			return err
		}
		return stopError(ctx, false, path, status)
	}
	fmt.Fprintf(status, "Done in %s.\n", time.Since(start).Round(10*time.Millisecond))
	return nil
}

// prepareTimeline reads one file and builds its own whole-file timeline. Read
// errors already name the path; later errors gain the path for directories.
func prepareTimeline(path, tracks string, playlist bool) (*timeline.Timeline, []int, error) {
	s, err := midifile.Read(path)
	if err != nil {
		return nil, nil, err
	}
	selected, err := timeline.ParseTracks(tracks, len(s.Tracks))
	if err != nil {
		return nil, nil, playlistError(playlist, path, err)
	}
	tl, err := timeline.Build(s, selected)
	if err != nil {
		return nil, nil, playlistError(playlist, path, err)
	}
	return tl, selected, nil
}

// playlistError adds the current entry's path to directory playback errors.
func playlistError(playlist bool, path string, err error) error {
	if !playlist {
		return err
	}
	return fmt.Errorf("%s: %w", path, err)
}

func previewPlaylist(files []string, playlist bool, opts playOptions) error {
	for i, path := range files {
		tl, _, err := prepareTimeline(path, opts.Tracks, playlist)
		if err != nil {
			return err
		}
		if len(tl.Events) == 0 {
			if !playlist {
				fmt.Println("No playable events in the selected tracks.")
				return nil
			}
			return playlistError(true, path, errors.New("no playable events in the selected tracks"))
		}
		if playlist {
			if i > 0 {
				fmt.Println()
			}
			fmt.Printf("File: %s\n", path)
		}
		printTimeline(tl, opts.Limit)
	}
	return nil
}

func playPlaylist(files []string, playlist bool, opts playOptions) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	var (
		out     drivers.Out
		managed *synth.Session
	)
	defer func() {
		if out != nil {
			out.Close()
		}
		if managed != nil {
			managed.Close()
		}
	}()

	status := opts.statusWriter()
	var lastUsed []uint8
	for i, path := range files {
		if ctx.Err() != nil {
			return stopError(ctx, playlist, path, status)
		}

		tl, selected, err := prepareTimeline(path, opts.Tracks, playlist)
		if err != nil {
			return err
		}
		if len(tl.Events) == 0 {
			return playlistError(playlist, path, errors.New("no playable events in the selected tracks"))
		}
		if ctx.Err() != nil {
			return stopError(ctx, playlist, path, status)
		}

		if out == nil {
			out, managed, err = startPlaybackOutput(ctx, opts, cancel)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return stopError(ctx, playlist, path, status)
				}
				return playlistError(playlist, path, err)
			}
		}
		if ctx.Err() != nil {
			return stopError(ctx, playlist, path, status)
		}

		used := usedChannels(tl.Events)
		lastUsed = used
		if err := playOneFile(ctx, out, managed, path, tl, selected, used, opts, playlist); err != nil {
			if errors.Is(err, errPlaylistStopped) {
				return stopError(ctx, playlist, path, status)
			}
			return playlistError(playlist, path, err)
		}

		if ctx.Err() != nil {
			silence(out, used)
			return stopError(ctx, playlist, path, status)
		}
		if i == len(files)-1 {
			break
		}
		if err := out.Send(midi.Reset()); err != nil {
			silence(out, used)
			return playlistError(playlist, path, fmt.Errorf("resetting MIDI before the next file: %w", err))
		}
	}

	if playlist && out != nil {
		// Best-effort cleanup after the final directory entry.
		silence(out, lastUsed)
	}
	return nil
}

// stopError reports intentional cancellation once on the status stream. An
// unexpected context cause, such as FluidSynth exiting, is returned with the
// current directory entry's path.
func stopError(ctx context.Context, playlist bool, path string, status io.Writer) error {
	if cause := context.Cause(ctx); !errors.Is(cause, context.Canceled) {
		return playlistError(playlist, path, cause)
	}
	fmt.Fprintln(status, "\nStopped.")
	return nil
}

// startPlaybackOutput selects and opens the destination once for the whole
// playlist, after the first playable file has been prepared.
func startPlaybackOutput(ctx context.Context, opts playOptions, cancel context.CancelCauseFunc) (drivers.Out, *synth.Session, error) {
	if !driver.Active() {
		return nil, nil, errors.New("cannot play: " + driver.Hint())
	}

	var (
		out     drivers.Out
		managed *synth.Session
		err     error
	)
	if opts.Port == "" && synth.Supported() {
		synthOptions := renderOptions(opts)
		managed, err = synth.Start(ctx, synthOptions)
		if err != nil {
			return nil, nil, err
		}
		out = managed.Port

		// Wake the event scheduler if the synthesizer dies during playback.
		go func() {
			select {
			case <-managed.Done():
				cancel(managed.ExitError())
			case <-ctx.Done():
			}
		}()
	} else {
		if opts.Synth.SoundFont != "" {
			return nil, nil, fmt.Errorf("--soundfont requires automatic FluidSynth playback on Linux")
		}
		if opts.Synth.BankSelect != "" {
			return nil, nil, fmt.Errorf("--bank-select requires automatic FluidSynth playback on Linux")
		}
		out, err = findOut(opts.Port)
		if err != nil {
			return nil, nil, err
		}
	}
	// gomidi's FindOutPort returns a closed port. Open is safe on an already-open port.
	if err := out.Open(); err != nil {
		if managed != nil {
			managed.Close()
		}
		return nil, nil, fmt.Errorf("opening MIDI output %q: %w", out.String(), err)
	}
	return out, managed, nil
}

func playOneFile(ctx context.Context, out drivers.Out, managed *synth.Session, path string, tl *timeline.Timeline, selected []int, used []uint8, opts playOptions, playlist bool) error {
	interrupted := func() error {
		silence(out, used)
		if cause := context.Cause(ctx); !errors.Is(cause, context.Canceled) {
			return cause
		}
		return errPlaylistStopped
	}

	scope := "all tracks"
	if len(selected) > 0 {
		scope = "tracks " + timeline.FormatTracks(selected)
	}
	destination := out.String()
	if managed != nil {
		destination = "FluidSynth"
	}
	status := opts.statusWriter()
	fmt.Fprintf(status, "Playing %s (%s) on %q — %d events, %s (Ctrl-C to stop)\n",
		path, scope, destination, len(tl.Events), formatDuration(tl.Duration))

	start := time.Now()
	for _, ev := range tl.Events {
		if ctx.Err() != nil {
			return interrupted()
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

		if ctx.Err() != nil {
			return interrupted()
		}
		if err := out.Send(ev.Msg); err != nil {
			silence(out, used)
			return fmt.Errorf("sending MIDI: %w", err)
		}
		if opts.Verbose {
			fmt.Fprintf(status, "[%s] track %d  %s\n", ev.At.Round(time.Millisecond), ev.Track, describe(ev.Msg))
		}
	}

	// Directory entries play out their full length, including trailing End Of
	// Track silence. Single files keep their original last-event timing plus
	// the managed synth drain.
	var end time.Time
	if playlist {
		end = start.Add(time.Duration(float64(tl.Duration) / opts.Speed))
	}
	if managed != nil {
		if drain := time.Now().Add(250 * time.Millisecond); end.IsZero() || drain.After(end) {
			end = drain
		}
	}
	if !end.IsZero() {
		if wait := time.Until(end); wait > 0 {
			timer := time.NewTimer(wait)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return interrupted()
			case <-timer.C:
			}
		}
	}
	fmt.Fprintf(status, "Done in %s.\n", time.Since(start).Round(10*time.Millisecond))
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
