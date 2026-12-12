package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/drivers"
	"gitlab.com/gomidi/midi/v2/smf"

	"github.com/jason/midi-kit/internal/driver"
)

func writePlaylistFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("placeholder"), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func writeDemoCopy(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(demoFile)
	if err != nil {
		t.Fatalf("reading %s: %v", demoFile, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func requireMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatalf("creating directory %s: %v", path, err)
	}
}

// previewFileHeaders returns the file path from each per-file dry-run header.
func previewFileHeaders(t *testing.T, result cliResult) []string {
	t.Helper()
	var headers []string
	for _, line := range strings.Split(result.stdout, "\n") {
		if path, ok := strings.CutPrefix(line, "File: "); ok {
			headers = append(headers, path)
		}
	}
	return headers
}

func requireStderrNotContains(t *testing.T, result cliResult, unwanted string) {
	t.Helper()
	if strings.Contains(result.stderr, unwanted) {
		t.Fatalf("stderr unexpectedly contains %q\n%s", unwanted, result.dump())
	}
}

// requireNoOutputSetup fails if the command reached driver or synth setup
// instead of stopping at input discovery.
func requireNoOutputSetup(t *testing.T, result cliResult) {
	t.Helper()
	requireStderrNotContains(t, result, "No MIDI port driver is compiled in")
	requireStderrNotContains(t, result, "FluidSynth")
}

const (
	// testCaptureFileEnv opts the re-exec helper into replacing its MIDI
	// driver with a file-backed output. Only playback tests set it.
	testCaptureFileEnv = "MIDI_KIT_TEST_CAPTURE_FILE"
	// testCaptureInterruptEnv makes the capture output send SIGINT to its own
	// process on the first note-on, standing in for Ctrl-C.
	testCaptureInterruptEnv = "MIDI_KIT_TEST_CAPTURE_INTERRUPT"
	testCapturePortName     = "midi-kit test capture"
)

func requireLivePortDriver(t *testing.T) {
	t.Helper()
	if !driver.Active() {
		t.Skip("MIDI port driver is not compiled in; run with -tags midi")
	}
}

// testCaptureDriver replaces the compiled-in driver in the re-exec helper. It
// keeps the original registry key so drivers.Get still finds it, but exposes
// only a file-backed output, so live playback tests need no synth or hardware.
type testCaptureDriver struct {
	name        string
	path        string
	interrupt   bool
	interrupted bool
	start       time.Time
	port        *testCapturePort
}

type testCapturePort struct {
	driver *testCaptureDriver
	open   bool
}

// installTestCaptureDriver replaces the registered driver with the capture
// driver, writing every sent message and its monotonic elapsed time to path.
func installTestCaptureDriver(path string) error {
	current := drivers.Get()
	if current == nil {
		return errors.New("no MIDI driver registered")
	}
	d := &testCaptureDriver{
		name:      current.String(),
		path:      path,
		interrupt: os.Getenv(testCaptureInterruptEnv) == "1",
		start:     time.Now(),
	}
	d.port = &testCapturePort{driver: d}
	drivers.Register(d)
	return nil
}

func (d *testCaptureDriver) String() string             { return d.name }
func (d *testCaptureDriver) Ins() ([]drivers.In, error) { return nil, nil }
func (d *testCaptureDriver) Outs() ([]drivers.Out, error) {
	return []drivers.Out{d.port}, nil
}
func (d *testCaptureDriver) Close() error { return d.port.Close() }

func (p *testCapturePort) Open() error             { p.open = true; return nil }
func (p *testCapturePort) Close() error            { p.open = false; return nil }
func (p *testCapturePort) IsOpen() bool            { return p.open }
func (p *testCapturePort) Number() int             { return 0 }
func (p *testCapturePort) String() string          { return testCapturePortName }
func (p *testCapturePort) Underlying() interface{} { return nil }
func (p *testCapturePort) Send(data []byte) error {
	if !p.open {
		return drivers.ErrPortClosed
	}
	return p.driver.record(data)
}

// record appends one line per message: elapsed nanoseconds and hex bytes. The
// file is opened per message so the parent can read it after process exit.
func (d *testCaptureDriver) record(data []byte) error {
	f, err := os.OpenFile(d.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := fmt.Fprintf(f, "%d %x\n", time.Since(d.start).Nanoseconds(), data)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}

	// The production signal handler is installed before the first message is
	// sent. Interrupt once so the event wait observes cancellation.
	if d.interrupt && !d.interrupted && isNoteOn(data) {
		d.interrupted = true
		proc, err := os.FindProcess(os.Getpid())
		if err != nil {
			return err
		}
		if err := proc.Signal(os.Interrupt); err != nil {
			return err
		}
	}
	return nil
}

func isNoteOn(data []byte) bool {
	return len(data) == 3 && data[0]&0xF0 == 0x90 && data[2] > 0
}

// capturedMessage is one message recorded by the test capture driver.
type capturedMessage struct {
	at   time.Duration
	data []byte
}

func readCapture(t *testing.T, path string) []capturedMessage {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		t.Fatalf("reading capture file %s: %v", path, err)
	}

	var messages []capturedMessage
	for n, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("capture line %d = %q; want elapsed and hex message", n+1, line)
		}
		ns, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			t.Fatalf("capture line %d elapsed %q: %v", n+1, fields[0], err)
		}
		data, err := hex.DecodeString(fields[1])
		if err != nil {
			t.Fatalf("capture line %d message %q: %v", n+1, fields[1], err)
		}
		messages = append(messages, capturedMessage{at: time.Duration(ns), data: data})
	}
	return messages
}

func capturedNoteOns(messages []capturedMessage) []uint8 {
	var keys []uint8
	for _, msg := range messages {
		if isNoteOn(msg.data) {
			keys = append(keys, msg.data[1])
		}
	}
	return keys
}

// writeTinyMIDI writes a one-track SMF with one note and an explicit trailing
// End Of Track, so tests control both note order and playlist duration.
func writeTinyMIDI(t *testing.T, path string, key uint8, onTick, offTick, endTick uint32) {
	t.Helper()
	if onTick > offTick || offTick > endTick {
		t.Fatalf("invalid fixture timing: on %d, off %d, end %d", onTick, offTick, endTick)
	}
	var track smf.Track
	track.Add(onTick, midi.NoteOn(0, key, 100))
	track.Add(offTick-onTick, midi.NoteOff(0, key))
	track.Close(endTick - offTick)

	s := smf.New()
	s.TimeFormat = smf.MetricTicks(480)
	if err := s.Add(track); err != nil {
		t.Fatalf("adding fixture track: %v", err)
	}
	if err := s.WriteFile(path); err != nil {
		t.Fatalf("writing fixture %s: %v", path, err)
	}
}

func TestCLIPlayDirectoryDryRun(t *testing.T) {
	dir := t.TempDir()

	// Deliberately create real MIDI entries out of filename order. Each is a
	// multi-track demo, but must appear as exactly one playlist entry.
	for _, name := range []string{"zeta.MID", "gamma.mIdI", "alpha.mid", "Beta.Midi", "delta.MIDI"} {
		writeDemoCopy(t, filepath.Join(dir, name))
	}

	// Entries discovery must ignore: other extensions, extensionless names,
	// nested directories (even ones named like MIDI files) and their contents.
	writePlaylistFile(t, filepath.Join(dir, "notes.txt"))
	writePlaylistFile(t, filepath.Join(dir, "alpha.mid.bak"))
	writePlaylistFile(t, filepath.Join(dir, "midi"))
	writePlaylistFile(t, filepath.Join(dir, "song.MP3"))
	requireMkdir(t, filepath.Join(dir, "nested.mid"))
	writePlaylistFile(t, filepath.Join(dir, "nested.mid", "inside.mid"))
	requireMkdir(t, filepath.Join(dir, "empty.midi"))
	requireMkdir(t, filepath.Join(dir, "subdir"))
	writePlaylistFile(t, filepath.Join(dir, "subdir", "deeper.midi"))

	wantFiles := []string{
		filepath.Join(dir, "Beta.Midi"),
		filepath.Join(dir, "alpha.mid"),
		filepath.Join(dir, "delta.MIDI"),
		filepath.Join(dir, "gamma.mIdI"),
		filepath.Join(dir, "zeta.MID"),
	}

	result := runCLI(t, "play", "--dry-run", "--tracks", "1", "--limit", "1", dir)
	requireExit(t, result, 0)
	requireStderrEmpty(t, result)
	if got := previewFileHeaders(t, result); !slices.Equal(got, wantFiles) {
		t.Fatalf("preview files = %#v, want %#v\n%s", got, wantFiles, result.dump())
	}

	// The options and preview limit apply inside every file, not once across
	// the playlist. Track 1 of the demo has 28 events, 27 beyond --limit 1.
	for _, want := range []string{
		"Selected tracks: 1",
		"Playable events: 28 · duration 0:08.0",
		"27 more events",
	} {
		if got := strings.Count(result.stdout, want); got != len(wantFiles) {
			t.Fatalf("%q appears %d times, want %d\n%s", want, got, len(wantFiles), result.dump())
		}
	}
}

func TestCLIPlayDirectoryErrors(t *testing.T) {
	t.Run("missing path preserves the path", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing", "song.mid")
		result := runCLI(t, "play", "--dry-run", missing)
		requireExit(t, result, 1)
		requireStdoutEmpty(t, result)
		requireStderrContains(t, result, missing)
		requireNoOutputSetup(t, result)
	})

	t.Run("empty directory before driver or synth", func(t *testing.T) {
		dir := t.TempDir()
		result := runCLI(t, "play", dir)
		requireExit(t, result, 1)
		requireStdoutEmpty(t, result)
		requireStderrContains(t, result, dir)
		requireStderrContainsFold(t, result, "no MIDI files")
		requireNoOutputSetup(t, result)
	})

	t.Run("directory without eligible files before driver or synth", func(t *testing.T) {
		dir := t.TempDir()
		writePlaylistFile(t, filepath.Join(dir, "notes.txt"))
		writePlaylistFile(t, filepath.Join(dir, "song.mid.bak"))
		requireMkdir(t, filepath.Join(dir, "tracks"))
		writePlaylistFile(t, filepath.Join(dir, "tracks", "inside.midi"))

		result := runCLI(t, "play", dir)
		requireExit(t, result, 1)
		requireStdoutEmpty(t, result)
		requireStderrContains(t, result, dir)
		requireStderrContainsFold(t, result, "no MIDI files")
		requireNoOutputSetup(t, result)
	})

	t.Run("malformed middle entry stops before next preview", func(t *testing.T) {
		dir := t.TempDir()
		first := filepath.Join(dir, "a.mid")
		middle := filepath.Join(dir, "b.mid")
		last := filepath.Join(dir, "c.mid")
		writeDemoCopy(t, first)
		if err := os.WriteFile(middle, []byte("not a midi file!"), 0o644); err != nil {
			t.Fatalf("writing %s: %v", middle, err)
		}
		writeDemoCopy(t, last)

		result := runCLI(t, "play", "--dry-run", dir)
		requireExit(t, result, 1)
		requireStderrContains(t, result, middle)
		requireStderrContainsFold(t, result, "invalid Standard MIDI File header")
		requireStdoutContains(t, result, "File: "+first)
		requireStdoutNotContains(t, result, "File: "+last)
		requireNoOutputSetup(t, result)
	})

	t.Run("unreadable directory before driver or synth", func(t *testing.T) {
		dir := t.TempDir()
		writePlaylistFile(t, filepath.Join(dir, "song.mid"))
		if err := os.Chmod(dir, 0o000); err != nil {
			t.Skipf("cannot make directory unreadable: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		if _, err := os.ReadDir(dir); err == nil {
			t.Skip("host does not enforce directory read permissions")
		}

		result := runCLI(t, "play", dir)
		requireExit(t, result, 1)
		requireStdoutEmpty(t, result)
		requireStderrContains(t, result, dir)
		requireStderrContainsFold(t, result, "permission denied")
		requireNoOutputSetup(t, result)
	})
}

func TestCLIPlayDirectoryPlayback(t *testing.T) {
	requireLivePortDriver(t)

	dir := t.TempDir()
	capture := filepath.Join(t.TempDir(), "capture.txt")
	t.Setenv(testCaptureFileEnv, capture)

	// Create the later filename first so playback must follow filename order,
	// not creation order. a.midi runs for 480 ticks (0.5s at 120 BPM) before
	// b.MID may start.
	writeTinyMIDI(t, filepath.Join(dir, "b.MID"), 64, 0, 240, 240)
	writeTinyMIDI(t, filepath.Join(dir, "a.midi"), 62, 0, 240, 480)

	// These must not be queued or played.
	writePlaylistFile(t, filepath.Join(dir, "notes.txt"))
	requireMkdir(t, filepath.Join(dir, "sub"))
	writeTinyMIDI(t, filepath.Join(dir, "sub", "nested.mid"), 67, 0, 240, 240)

	result := runCLI(t, "play", "--port", testCapturePortName, dir)
	requireExit(t, result, 0)
	requireStderrEmpty(t, result)
	requireStdoutContains(t, result, "Playing "+filepath.Join(dir, "a.midi"))
	requireStdoutContains(t, result, "Playing "+filepath.Join(dir, "b.MID"))

	messages := readCapture(t, capture)
	if got, want := capturedNoteOns(messages), []uint8{62, 64}; !slices.Equal(got, want) {
		t.Fatalf("note-ons = %v, want %v\ncapture: %v\n%s", got, want, messages, result.dump())
	}

	firstOn, secondOn, reset := -1, -1, -1
	for i, msg := range messages {
		switch {
		case isNoteOn(msg.data):
			if firstOn < 0 {
				firstOn = i
			} else if secondOn < 0 {
				secondOn = i
			}
		case len(msg.data) == 1 && msg.data[0] == midi.Reset()[0]:
			reset = i
		}
	}
	if gap := messages[secondOn].at - messages[firstOn].at; gap < 450*time.Millisecond {
		t.Fatalf("second file note-on after %s; want the first file to finish first\ncapture: %v", gap, messages)
	}
	if reset <= firstOn || reset >= secondOn {
		t.Fatalf("reset at index %d; want it between the files (%d and %d)\ncapture: %v", reset, firstOn, secondOn, messages)
	}
}

func TestCLIPlayDirectoryStopsOnFileError(t *testing.T) {
	requireLivePortDriver(t)

	dir := t.TempDir()
	capture := filepath.Join(t.TempDir(), "capture.txt")
	t.Setenv(testCaptureFileEnv, capture)

	first := filepath.Join(dir, "a.mid")
	middle := filepath.Join(dir, "b.mid")
	last := filepath.Join(dir, "c.mid")
	writeTinyMIDI(t, first, 60, 0, 240, 240)
	if err := os.WriteFile(middle, []byte("not a midi file!"), 0o644); err != nil {
		t.Fatalf("writing %s: %v", middle, err)
	}
	writeTinyMIDI(t, last, 66, 0, 240, 240)

	result := runCLI(t, "play", "--port", testCapturePortName, dir)
	requireExit(t, result, 1)
	requireStderrContains(t, result, middle)
	requireStderrContainsFold(t, result, "invalid Standard MIDI File header")
	requireStdoutContains(t, result, "Playing "+first)

	if got, want := capturedNoteOns(readCapture(t, capture)), []uint8{60}; !slices.Equal(got, want) {
		t.Fatalf("note-ons = %v, want only the first file's %v\n%s", got, want, result.dump())
	}
}

func TestCLIPlayDirectoryInterrupt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.Interrupt is not supported on Windows")
	}
	requireLivePortDriver(t)

	dir := t.TempDir()
	capture := filepath.Join(t.TempDir(), "capture.txt")
	t.Setenv(testCaptureFileEnv, capture)
	t.Setenv(testCaptureInterruptEnv, "1")

	// The first file keeps a note sounding for 960 ticks (1s), leaving the
	// event wait enough time to observe the signal sent on its note-on.
	writeTinyMIDI(t, filepath.Join(dir, "a.mid"), 60, 0, 960, 960)
	writeTinyMIDI(t, filepath.Join(dir, "b.mid"), 64, 0, 240, 240)

	result := runCLI(t, "play", "--port", testCapturePortName, dir)
	requireExit(t, result, 0)
	requireStderrEmpty(t, result)
	requireStdoutContains(t, result, "Stopped.")

	messages := readCapture(t, capture)
	if got, want := capturedNoteOns(messages), []uint8{60}; !slices.Equal(got, want) {
		t.Fatalf("note-ons = %v, want only the first file's %v\n%s", got, want, result.dump())
	}

	var controls []uint8
	for _, msg := range messages {
		if len(msg.data) == 3 && msg.data[0] == 0xB0 {
			controls = append(controls, msg.data[1])
		}
	}
	for _, want := range []uint8{midi.AllSoundOff, midi.AllNotesOff} {
		if !slices.Contains(controls, want) {
			t.Fatalf("capture lacks silence controller %d; controllers = %v\n%s", want, controls, result.dump())
		}
	}
}

func TestCLIPlaySingleFilePlayback(t *testing.T) {
	requireLivePortDriver(t)

	capture := filepath.Join(t.TempDir(), "capture.txt")
	t.Setenv(testCaptureFileEnv, capture)
	path := filepath.Join(t.TempDir(), "solo.mid")
	writeTinyMIDI(t, path, 65, 0, 240, 240)

	result := runCLI(t, "play", "--port", testCapturePortName, path)
	requireExit(t, result, 0)
	requireStderrEmpty(t, result)
	requireStdoutContains(t, result, "Playing "+path)

	messages := readCapture(t, capture)
	if got, want := capturedNoteOns(messages), []uint8{65}; !slices.Equal(got, want) {
		t.Fatalf("note-ons = %v, want %v\n%s", got, want, result.dump())
	}
	for _, msg := range messages {
		if len(msg.data) == 1 && msg.data[0] == midi.Reset()[0] {
			t.Fatalf("single-file playback sent a playlist reset\n%s", result.dump())
		}
	}
}
