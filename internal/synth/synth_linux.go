//go:build linux

package synth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gitlab.com/gomidi/midi/v2/drivers"

	"github.com/jason/midi-kit/internal/timeline"
)

const (
	defaultStartupTimeout = 12 * time.Second
	defaultPollInterval   = 30 * time.Millisecond
)

// defaultSoundfonts are common system-wide General MIDI SoundFonts, most
// preferred first. They are deliberately not user-specific.
var defaultSoundfonts = []string{
	"/usr/share/soundfonts/FluidR3_GM.sf2",
	"/usr/share/sounds/sf2/FluidR3_GM.sf2",
	"/usr/share/soundfonts/default-GM.sf2",
	"/usr/share/sounds/sf2/default-GM.sf2",
	"/usr/share/soundfonts/default.sf2",
	"/usr/share/sounds/sf2/default.sf2",
}

// Supported reports whether automatic FluidSynth playback is available in
// this build.
func Supported() bool { return true }

// startEnvironment holds the process and port operations used by Start. Tests
// replace them to avoid spawning a real synthesizer.
type startEnvironment struct {
	lookPath       func(string) (string, error)
	outs           func() ([]drivers.Out, error)
	command        func(string, ...string) *exec.Cmd
	stdout         func() *os.File
	defaults       []string
	configDir      string
	startupTimeout time.Duration
	pollInterval   time.Duration
	closeTimeout   time.Duration
}

func defaultEnvironment() *startEnvironment {
	return &startEnvironment{
		lookPath:       exec.LookPath,
		outs:           drivers.Outs,
		command:        exec.Command,
		stdout:         func() *os.File { return os.Stdout },
		defaults:       defaultSoundfonts,
		startupTimeout: defaultStartupTimeout,
		pollInterval:   defaultPollInterval,
		closeTimeout:   defaultCloseTimeout,
	}
}

// Start launches a private FluidSynth for playback and waits for its ALSA
// sequencer port to become visible through gomidi's active driver.
//
// The returned Session.Port is closed; the caller owns opening and closing it.
func Start(ctx context.Context, opts Options) (*Session, error) {
	return startWith(ctx, opts, defaultEnvironment())
}

func startWith(ctx context.Context, opts Options, env *startEnvironment) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("starting FluidSynth: %w", err)
	}
	if err := opts.Validate(); err != nil {
		return nil, err
	}

	fluid, err := env.lookPath("fluidsynth")
	if err != nil {
		return nil, missingFluidSynth()
	}

	sf, err := resolveSoundfont(opts.SoundFont, env.defaults)
	if err != nil {
		return nil, err
	}

	name := uniquePortName()
	readyMarker := name + "-ready"
	cfgPath, err := writePrivateConfig(env.configDir, name, opts)
	if err != nil {
		return nil, fmt.Errorf("creating private FluidSynth config: %w", err)
	}
	// The config is only needed while the child starts. Remove it on every
	// path; after the ready marker, both config passes have completed.
	defer func() { _ = os.Remove(cfgPath) }()

	// FluidSynth loads the system and user config files before an explicit
	// -f file, in both its early and late config passes. The private -f file
	// is therefore last and pins the port, channel count and any requested
	// bank mode. -i is omitted so the interactive shell and readiness echo run.
	//
	// With Options.Output the audio goes to a file instead of the audio
	// server. The sample rate and format are repeated in the private config,
	// which FluidSynth loads after these options and which therefore wins.
	audio := []string{"-a", "pulseaudio"}
	if opts.Output != "" {
		audio = []string{"-a", "file", "-r", strconv.Itoa(outputSampleRate), "-O", outputFormat}
		if opts.Output == "-" {
			// Descriptor 3 is the audio pipe, attached below.
			audio = append(audio, "-T", "raw", "-o", "audio.file.name=/dev/fd/3")
		} else {
			audio = append(audio, "-o", "audio.file.name="+opts.Output)
		}
	}
	args := append([]string{"-q"}, audio...)
	args = append(args,
		"-m", "alsa_seq",
		"-p", name,
		"-o", "midi.autoconnect=0",
		"-f", cfgPath,
		"--", sf,
	)

	cmd := env.command(fluid, args...)
	prepareCommand(cmd)
	ready := newReadyWriter(readyMarker)
	cmd.Stdout = ready

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("preparing FluidSynth input: %w", err)
	}

	s := &Session{
		name:    name,
		cmd:     cmd,
		stdin:   stdin,
		done:    make(chan struct{}),
		closeAt: env.closeTimeout,
	}

	var audioWrite *os.File
	if opts.Output == "-" {
		// midi-kit's stdout must not be handed to FluidSynth, which
		// truncates the file it opens (evidence 34 and 35 of task 0001):
		// that would blank the WAV header and what a shell redirect such as
		// >> had preserved. The child writes to a private pipe instead and
		// the stream is relayed to stdout behind the header.
		sink := env.stdout()
		// A vanished reader must surface as a write error, not kill midi-kit.
		signal.Ignore(syscall.SIGPIPE)
		if _, err := sink.Write(wavHeader()); err != nil {
			_ = stdin.Close()
			return nil, fmt.Errorf("writing the WAV header to stdout: %w", err)
		}
		audioRead, writeEnd, err := os.Pipe()
		if err != nil {
			_ = stdin.Close()
			return nil, fmt.Errorf("creating the audio stream pipe: %w", err)
		}
		audioWrite = writeEnd
		s.stream = &audioStream{out: sink, read: audioRead, done: make(chan struct{})}
		cmd.ExtraFiles = []*os.File{writeEnd}
	}

	if err := s.start(); err != nil {
		_ = stdin.Close()
		if s.stream != nil {
			// No relay is running yet; just release the pipe.
			_ = audioWrite.Close()
			_ = s.stream.read.Close()
		}
		return nil, fmt.Errorf("starting FluidSynth: %w", err)
	}
	if s.stream != nil {
		go s.stream.relay(s)
		// The child now holds the only write end, so the relay sees EOF as
		// soon as FluidSynth exits.
		_ = audioWrite.Close()
	}

	// The echo command is buffered until the interactive shell starts, which
	// happens only after new_fluid_audio_driver succeeds. Its exact response
	// proves both audio initialization and a usable command channel.
	if _, err := io.WriteString(stdin, "echo "+readyMarker+"\n"); err != nil {
		s.Close()
		if exitErr := s.ExitError(); exitErr != nil {
			return nil, fmt.Errorf("starting FluidSynth: %w", exitErr)
		}
		return nil, fmt.Errorf("starting FluidSynth: sending readiness probe: %w", err)
	}

	port, err := s.waitForPort(ctx, env.outs, ready.Ready(), env.startupTimeout, env.pollInterval)
	if err != nil {
		// Stop and reap the child before reporting a startup failure.
		s.Close()
		return nil, err
	}
	// The child has consumed the config in both passes by now.
	if err := os.Remove(cfgPath); err != nil && !os.IsNotExist(err) {
		s.Close()
		return nil, fmt.Errorf("removing private FluidSynth config: %w", err)
	}
	s.Port = port
	return s, nil
}

// resolveSoundfont validates an explicit path or finds a system SoundFont.
// An explicit path is converted to an absolute path in the error and the
// returned value.
// missingFluidSynth explains how to get FluidSynth or work around its absence.
func missingFluidSynth() error {
	return errors.New(`automatic FluidSynth playback requires "fluidsynth" on PATH, but it was not found.

Install it (Fedora: sudo dnf install fluidsynth; Debian/Ubuntu: sudo apt install fluidsynth),
or select an existing synthesizer MIDI port instead`)
}

// Render writes the playback of tl to the file named by opts.Output as fast
// as FluidSynth can compute it. The timeline is handed over as a private
// one-track MIDI file, which is removed afterwards. No MIDI port is opened.
func Render(ctx context.Context, opts Options, tl *timeline.Timeline, speed float64) error {
	return renderWith(ctx, opts, tl, speed, defaultEnvironment())
}

func renderWith(ctx context.Context, opts Options, tl *timeline.Timeline, speed float64, env *startEnvironment) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("rendering %s: %w", opts.Output, err)
	}
	if err := opts.Validate(); err != nil {
		return err
	}
	if opts.Output == "" || opts.Output == "-" {
		return errors.New("rendering needs an output file")
	}

	fluid, err := env.lookPath("fluidsynth")
	if err != nil {
		return missingFluidSynth()
	}
	sf, err := resolveSoundfont(opts.SoundFont, env.defaults)
	if err != nil {
		return err
	}

	// The caller's cancellation ends the render; the incomplete output file
	// must not be mistaken for a finished one.
	midiFile, err := os.CreateTemp(env.configDir, "midi-kit-*.mid")
	if err != nil {
		return fmt.Errorf("creating the temporary MIDI file: %w", err)
	}
	defer func() { _ = os.Remove(midiFile.Name()) }()
	if err := tl.Encode(midiFile, speed); err != nil {
		_ = midiFile.Close()
		return fmt.Errorf("encoding the playback for FluidSynth: %w", err)
	}
	if err := midiFile.Close(); err != nil {
		return fmt.Errorf("writing the temporary MIDI file: %w", err)
	}

	// -ni renders the MIDI file to the audio file and exits, without a shell
	// or an audio server. -q keeps FluidSynth silent on a normal render; its
	// errors still reach stderr.
	args := []string{"-q", "-ni", "-r", strconv.Itoa(outputSampleRate), "-O", outputFormat, "-F", opts.Output}
	if opts.BankSelect != "" {
		args = append(args, "-o", "synth.midi-bank-select="+opts.BankSelect)
	}
	args = append(args, "--", sf, midiFile.Name())
	cmd := env.command(fluid, args...)
	prepareCommand(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting FluidSynth: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	select {
	case err := <-exited:
		if err != nil {
			return fmt.Errorf("rendering %s: %w", opts.Output, err)
		}
	case <-ctx.Done():
		terminateProcess(cmd.Process)
		<-exited
		_ = os.Remove(opts.Output)
		return ctx.Err()
	}

	// FluidSynth reports a file it cannot open on stderr and still exits 0,
	// so the result is checked directly.
	info, err := os.Stat(opts.Output)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return fmt.Errorf("FluidSynth wrote no audio to %s", opts.Output)
	}
	return nil
}

func resolveSoundfont(supplied string, defaults []string) (string, error) {
	if supplied != "" {
		abs, err := filepath.Abs(supplied)
		if err != nil {
			return "", fmt.Errorf("resolving SoundFont %q: %w", supplied, err)
		}
		if err := checkSoundfont(abs); err != nil {
			return "", fmt.Errorf("SoundFont %s: %w", abs, err)
		}
		return abs, nil
	}

	var looked []string
	for _, path := range defaults {
		if err := checkSoundfont(path); err == nil {
			return path, nil
		}
		looked = append(looked, path)
	}

	var b strings.Builder
	b.WriteString("no SoundFont found for automatic FluidSynth playback; looked for:\n")
	for _, path := range looked {
		fmt.Fprintf(&b, "  %s\n", path)
	}
	b.WriteString("install a General MIDI SoundFont (Fedora: sudo dnf install fluid-soundfont-gm; Debian/Ubuntu: sudo apt install fluid-soundfont-gm)\nor pass --soundfont PATH")
	return "", errors.New(b.String())
}

func checkSoundfont(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return errors.New("not found")
		}
		return err
	}
	if info.IsDir() {
		return errors.New("is a directory, not a SoundFont file")
	}
	if !info.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	return nil
}

// writePrivateConfig creates a 0600 command config that pins the settings an
// implicit ~/.fluidsynth or /etc/fluidsynth.conf could otherwise override.
// The caller must remove the returned path.
func writePrivateConfig(dir, name string, opts Options) (string, error) {
	f, err := os.CreateTemp(dir, "midi-kit-*.cfg")
	if err != nil {
		return "", err
	}
	path := f.Name()
	content := fmt.Sprintf("set midi.portname %s\nset midi.autoconnect 0\nset synth.midi-channels 16\n", name)
	if opts.BankSelect != "" {
		content += "set synth.midi-bank-select " + opts.BankSelect + "\n"
	}
	if opts.Output != "" {
		// FluidSynth applies -r and -O before it loads any config file, so a
		// config file wins over them (evidence: task 0001, run 12). This file
		// is loaded last, which keeps the audio in the format the output
		// expects: 16-bit stereo at 44.1 kHz.
		content += fmt.Sprintf("set synth.sample-rate %d\nset audio.file.format %s\nset synth.audio-channels %d\n",
			outputSampleRate, outputFormat, outputChannels)
	}
	if _, err := io.WriteString(f, content); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// waitForPort waits for the interactive-shell readiness echo, then for the
// private ALSA port. FluidSynth creates its MIDI port before starting the
// audio driver, so a visible port alone is not evidence that playback works.
func (s *Session) waitForPort(ctx context.Context, outs func() ([]drivers.Out, error), ready <-chan struct{}, timeout, interval time.Duration) (drivers.Out, error) {
	if timeout <= 0 {
		timeout = defaultStartupTimeout
	}
	if interval <= 0 {
		interval = defaultPollInterval
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ready:
	case <-ctx.Done():
		return nil, fmt.Errorf("starting FluidSynth: %w", ctx.Err())
	case <-s.done:
		return nil, s.startupExitError()
	case <-timer.C:
		return nil, fmt.Errorf("timed out after %s waiting for FluidSynth to become ready", timeout)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var lastErr error
	for {
		if ports, err := outs(); err != nil {
			lastErr = err
		} else if port := matchPort(ports, s.name); port != nil {
			// Do not hand out a port from a process that has already died.
			select {
			case <-s.done:
			case <-ctx.Done():
				return nil, fmt.Errorf("starting FluidSynth: %w", ctx.Err())
			default:
				return port, nil
			}
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("starting FluidSynth: %w", ctx.Err())
		case <-s.done:
			return nil, s.startupExitError()
		case <-timer.C:
			msg := fmt.Sprintf("timed out after %s waiting for the FluidSynth MIDI port %q to appear", timeout, s.name)
			if lastErr != nil {
				msg += fmt.Sprintf(" (listing MIDI outputs failed: %v)", lastErr)
			}
			return nil, errors.New(msg)
		case <-ticker.C:
		}
	}
}

func (s *Session) startupExitError() error {
	if err := s.ExitError(); err != nil {
		return fmt.Errorf("starting FluidSynth: %w", err)
	}
	return fmt.Errorf("FluidSynth (%s) exited during startup", s.name)
}

const maxReadyLine = 4096

// readyWriter consumes the child's stdout and waits for the exact response to
// the readiness echo command. FluidSynth writes the interactive prompt and
// command responses with raw writes, so this does not depend on C stdio
// buffering or localized banner text. All stdout is discarded.
type readyWriter struct {
	marker string
	ready  chan struct{}
	once   sync.Once

	mu    sync.Mutex
	line  []byte
	found bool
}

func newReadyWriter(marker string) *readyWriter {
	return &readyWriter{marker: marker, ready: make(chan struct{})}
}

func (w *readyWriter) Ready() <-chan struct{} { return w.ready }

func (w *readyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.found {
		return len(p), nil
	}

	for _, b := range p {
		if b != '\n' {
			if len(w.line) < maxReadyLine {
				w.line = append(w.line, b)
			}
			continue
		}
		line := strings.TrimSpace(string(w.line))
		w.line = w.line[:0]
		// The prompt is normally "> " on the same line as the response.
		if strings.HasPrefix(line, ">") {
			line = strings.TrimSpace(strings.TrimPrefix(line, ">"))
		}
		if line == w.marker {
			w.found = true
			w.once.Do(func() { close(w.ready) })
			return len(p), nil
		}
	}
	return len(p), nil
}

// matchPort returns only the port containing this session's generated name as
// a complete token. Real drivers decorate names, e.g.
// "FLUID Synth (123):midi-kit-123-1 128:0", so the name is matched as a
// substring with token boundaries; it never falls back to another synthesizer
// or Midi Through.
func matchPort(ports []drivers.Out, name string) drivers.Out {
	for _, port := range ports {
		if containsToken(port.String(), name) {
			return port
		}
	}
	return nil
}

func containsToken(s, token string) bool {
	for offset := 0; offset < len(s); {
		i := strings.Index(s[offset:], token)
		if i < 0 {
			return false
		}
		i += offset
		end := i + len(token)
		if (i == 0 || !isTokenByte(s[i-1])) && (end == len(s) || !isTokenByte(s[end])) {
			return true
		}
		offset = i + 1
	}
	return false
}

func isTokenByte(b byte) bool {
	return b == '-' || b == '_' ||
		(b >= '0' && b <= '9') ||
		(b >= 'a' && b <= 'z') ||
		(b >= 'A' && b <= 'Z')
}

var portCounter atomic.Uint64

func uniquePortName() string {
	return fmt.Sprintf("midi-kit-%d-%d", os.Getpid(), portCounter.Add(1))
}

func prepareCommand(cmd *exec.Cmd) {
	// A separate process group keeps the terminal's Ctrl-C from killing the
	// synthesizer independently of midi-kit's own orderly cleanup.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// FluidSynth's diagnostics are useful; its stdout is consumed by the
	// readiness watcher instead.
	cmd.Stderr = os.Stderr
}

func terminateProcess(p *os.Process) {
	if p == nil || p.Pid <= 0 {
		return
	}
	if err := syscall.Kill(-p.Pid, syscall.SIGKILL); err != nil {
		_ = p.Kill()
	}
}
