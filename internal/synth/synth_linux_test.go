//go:build linux

package synth

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/drivers"
	"gitlab.com/gomidi/midi/v2/smf"

	"github.com/jason/midi-kit/internal/timeline"
)

// TestSynthHelperProcess is re-executed as a stand-in for fluidsynth.
func TestSynthHelperProcess(t *testing.T) {
	if os.Getenv("MIDI_KIT_SYNTH_HELPER") != "1" {
		return
	}
	switch os.Getenv("MIDI_KIT_SYNTH_HELPER_MODE") {
	case "exit-now":
		os.Exit(0)
	case "exit-after-port":
		time.Sleep(200 * time.Millisecond)
		os.Exit(0)
	case "ignore-eof":
		_, _ = io.Copy(io.Discard, os.Stdin)
		time.Sleep(time.Hour)
	case "no-marker":
		helperShell(false, false, false)
	case "ready-shell":
		helperShell(true, false, false)
	case "ready-exit-after":
		helperShell(true, false, true)
	case "ready-shell-ignore-quit":
		helperShell(true, true, false)
	case "ready-shell-audio":
		helperAudio()
	case "ready-shell-audio-late":
		helperShellThenAudio()
	case "render-write":
		helperRender(false)
	case "render-write-slow":
		helperRender(true)
	case "render-fail":
		os.Exit(3)
	default:
		os.Exit(2)
	}
}

// helperRender stands in for FluidSynth's fast render: it writes a short
// stand-in audio file where -F points and exits.
func helperRender(slow bool) {
	if err := os.WriteFile(os.Getenv("MIDI_KIT_RENDER_OUTPUT"), []byte("RIFF....audio"), 0o644); err != nil {
		os.Exit(4)
	}
	if slow {
		time.Sleep(time.Hour)
	}
	os.Exit(0)
}

// helperAudio writes raw bytes to descriptor 3 the way FluidSynth's file
// driver writes PCM, then runs the shell.
func helperAudio() {
	if _, err := os.NewFile(3, "audio").WriteString("PCM!"); err != nil {
		fmt.Fprintln(os.Stderr, "helper audio write:", err)
	}
	helperShell(true, false, false)
}

// helperShellThenAudio answers the readiness echo first and writes PCM to
// descriptor 3 only 300 ms later, like a synthesizer that starts rendering
// after playback begins.
func helperShellThenAudio() {
	fmt.Fprint(os.Stdout, "> ")
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "echo ") {
			fmt.Fprintln(os.Stdout, strings.TrimPrefix(line, "echo "))
			time.Sleep(300 * time.Millisecond)
			if _, err := os.NewFile(3, "audio").WriteString("PCM!"); err != nil {
				fmt.Fprintln(os.Stderr, "helper audio write:", err)
			}
			continue
		}
		if line == "quit" {
			os.Exit(0)
		}
	}
	os.Exit(42)
}

// helperShell simulates FluidSynth's interactive shell. When prompt is true it
// emits "> " and answers "echo ARG" with ARG, like fluid_handle_echo.
func helperShell(prompt, ignoreQuit, exitAfterEcho bool) {
	if prompt {
		fmt.Fprint(os.Stdout, "> ")
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if prompt && strings.HasPrefix(line, "echo ") {
			fmt.Fprintln(os.Stdout, strings.TrimPrefix(line, "echo "))
			if exitAfterEcho {
				time.Sleep(500 * time.Millisecond)
				os.Exit(0)
			}
			continue
		}
		if line == "quit" && !ignoreQuit {
			os.Exit(0)
		}
	}
	if ignoreQuit {
		time.Sleep(time.Hour)
	}
	// Exit 42 on EOF without quit proves Close requested a clean shutdown.
	os.Exit(42)
}

type fakePort struct {
	name   string
	opened bool
}

func (p *fakePort) Open() error            { p.opened = true; return nil }
func (p *fakePort) Close() error           { p.opened = false; return nil }
func (p *fakePort) IsOpen() bool           { return p.opened }
func (p *fakePort) Number() int            { return 0 }
func (p *fakePort) String() string         { return p.name }
func (p *fakePort) Underlying() any        { return nil }
func (p *fakePort) Send(data []byte) error { return nil }

type commandCall struct {
	path       string
	args       []string
	cmd        *exec.Cmd
	configPath string
	configData []byte
	configMode os.FileMode
}

func (c *commandCall) portName() string { return argValue(c.args, "-p") }

func argValue(args []string, flag string) string {
	for i, arg := range args {
		if arg == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func testEnvironment(t *testing.T, mode string) (*startEnvironment, *commandCall) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	call := &commandCall{}
	env := &startEnvironment{
		lookPath: func(name string) (string, error) {
			if name != "fluidsynth" {
				return "", fmt.Errorf("unexpected lookup %q", name)
			}
			return "/usr/bin/fluidsynth", nil
		},
		command: func(path string, args ...string) *exec.Cmd {
			call.path = path
			call.args = append([]string(nil), args...)
			if cfg := argValue(args, "-f"); cfg != "" {
				call.configPath = cfg
				info, err := os.Stat(cfg)
				if err != nil {
					t.Fatalf("stat private config: %v", err)
				}
				call.configMode = info.Mode().Perm()
				data, err := os.ReadFile(cfg)
				if err != nil {
					t.Fatalf("read private config: %v", err)
				}
				call.configData = data
			}
			cmd := exec.Command(exe, "-test.run=^TestSynthHelperProcess$")
			cmd.Env = append(os.Environ(),
				"MIDI_KIT_SYNTH_HELPER=1",
				"MIDI_KIT_SYNTH_HELPER_MODE="+mode,
			)
			call.cmd = cmd
			return cmd
		},
		defaults:       []string{"/nonexistent/default.sf2"},
		configDir:      t.TempDir(),
		startupTimeout: 2 * time.Second,
		pollInterval:   5 * time.Millisecond,
		closeTimeout:   2 * time.Second,
	}
	return env, call
}

// sinkFile returns a fresh, empty file standing in for the process's stdout.
func sinkFile(t *testing.T) *os.File {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatalf("creating stdout stand-in: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func writeSoundfont(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.sf2")
	if err := os.WriteFile(path, []byte("RIFF....sfbk"), 0o644); err != nil {
		t.Fatalf("writing test SoundFont: %v", err)
	}
	return path
}

func assertConfigDirEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading config dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("private config files left behind: %v", entries)
	}
}

func TestStartSucceedsWithPinnedConfigAndCloseRequestsQuit(t *testing.T) {
	sf := writeSoundfont(t)
	env, call := testEnvironment(t, "ready-shell")
	var matching *fakePort
	env.outs = func() ([]drivers.Out, error) {
		name := call.portName()
		if name == "" {
			return nil, errors.New("port name not captured")
		}
		matching = &fakePort{name: "FLUID Synth (999):" + name + " 128:0"}
		return []drivers.Out{
			&fakePort{name: "Midi Through Port-0 14:0"},
			matching,
			&fakePort{name: "Some Other Synth 129:0"},
		}, nil
	}

	session, err := startWith(context.Background(), Options{SoundFont: sf}, env)
	if err != nil {
		t.Fatalf("startWith: %v", err)
	}
	name := call.portName()
	if call.path != "/usr/bin/fluidsynth" {
		t.Fatalf("command path = %q", call.path)
	}
	wantArgs := []string{
		"-q",
		"-a", "pulseaudio",
		"-m", "alsa_seq",
		"-p", name,
		"-o", "midi.autoconnect=0",
		"-f", call.configPath,
		"--", sf,
	}
	if !reflect.DeepEqual(call.args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", call.args, wantArgs)
	}
	if len(call.cmd.ExtraFiles) != 0 {
		t.Fatalf("stdout was passed to the child without --output: %v", call.cmd.ExtraFiles)
	}
	if call.configPath == "" {
		t.Fatal("no private config passed with -f")
	}
	if filepath.Dir(call.configPath) != env.configDir {
		t.Fatalf("config path %q is outside %q", call.configPath, env.configDir)
	}
	if call.configMode&0o077 != 0 {
		t.Fatalf("private config mode = %o, want owner-only", call.configMode)
	}
	wantConfig := fmt.Sprintf("set midi.portname %s\nset midi.autoconnect 0\nset synth.midi-channels 16\n", name)
	if string(call.configData) != wantConfig {
		t.Fatalf("config = %q, want %q", call.configData, wantConfig)
	}
	if _, err := os.Stat(call.configPath); !os.IsNotExist(err) {
		t.Fatalf("private config still exists after startup: %v", err)
	}
	assertConfigDirEmpty(t, env.configDir)

	if !strings.HasPrefix(name, fmt.Sprintf("midi-kit-%d-", os.Getpid())) {
		t.Fatalf("port name %q is not private to this process", name)
	}
	if session.Port != matching {
		t.Fatalf("Port = %v, want matching private port", session.Port)
	}
	if session.Port.IsOpen() {
		t.Fatal("Port should be returned closed")
	}
	if err := session.ExitError(); err != nil {
		t.Fatalf("ExitError while running = %v", err)
	}

	closed := make(chan struct{})
	go func() {
		session.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not return")
	}
	select {
	case <-session.Done():
	case <-time.After(time.Second):
		t.Fatal("Done was not closed after Close")
	}
	if err := session.ExitError(); err != nil {
		t.Fatalf("ExitError after intentional Close = %v", err)
	}
	if call.cmd.ProcessState == nil || !call.cmd.ProcessState.Success() {
		t.Fatalf("fake synthesizer did not receive quit before EOF: %v", call.cmd.ProcessState)
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestStartPinsRequestedBankSelect(t *testing.T) {
	env, call := testEnvironment(t, "ready-shell")
	env.outs = func() ([]drivers.Out, error) {
		return []drivers.Out{&fakePort{name: "FLUID Synth:" + call.portName()}}, nil
	}
	session, err := startWith(context.Background(), Options{SoundFont: writeSoundfont(t), BankSelect: "mma"}, env)
	if err != nil {
		t.Fatalf("startWith: %v", err)
	}
	defer session.Close()
	if !strings.Contains(string(call.configData), "\nset synth.midi-bank-select mma\n") {
		t.Fatalf("bank mode missing from private config: %q", call.configData)
	}
}

func TestStartOutputFileUsesFileDriver(t *testing.T) {
	sf := writeSoundfont(t)
	env, call := testEnvironment(t, "ready-shell")
	env.outs = func() ([]drivers.Out, error) {
		return []drivers.Out{&fakePort{name: "FLUID Synth:" + call.portName()}}, nil
	}
	sink := sinkFile(t)
	env.stdout = func() *os.File { return sink }

	session, err := startWith(context.Background(), Options{SoundFont: sf, BankSelect: "mma", Output: "/tmp/render/song.flac"}, env)
	if err != nil {
		t.Fatalf("startWith: %v", err)
	}
	defer session.Close()
	name := call.portName()
	wantArgs := []string{
		"-q",
		"-a", "file",
		"-r", "44100",
		"-O", "s16",
		"-o", "audio.file.name=/tmp/render/song.flac",
		"-m", "alsa_seq",
		"-p", name,
		"-o", "midi.autoconnect=0",
		"-f", call.configPath,
		"--", sf,
	}
	if !reflect.DeepEqual(call.args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", call.args, wantArgs)
	}
	// A config file wins over -r and -O, so the format is pinned here as well.
	wantConfig := fmt.Sprintf("set midi.portname %s\nset midi.autoconnect 0\nset synth.midi-channels 16\n"+
		"set synth.midi-bank-select mma\nset synth.sample-rate 44100\nset audio.file.format s16\nset synth.audio-channels 1\n", name)
	if string(call.configData) != wantConfig {
		t.Fatalf("config = %q, want %q", call.configData, wantConfig)
	}
	if len(call.cmd.ExtraFiles) != 0 {
		t.Fatalf("stdout was passed to the child for a file output: %v", call.cmd.ExtraFiles)
	}
	if data, _ := os.ReadFile(sink.Name()); len(data) != 0 {
		t.Fatalf("stdout stand-in holds %d bytes, want none for a file output", len(data))
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestStartOutputStreamRelaysAudioBehindHeader(t *testing.T) {
	sf := writeSoundfont(t)
	env, call := testEnvironment(t, "ready-shell-audio")
	env.outs = func() ([]drivers.Out, error) {
		return []drivers.Out{&fakePort{name: "FLUID Synth:" + call.portName()}}, nil
	}
	sink := sinkFile(t)
	env.stdout = func() *os.File { return sink }

	session, err := startWith(context.Background(), Options{SoundFont: sf, Output: "-"}, env)
	if err != nil {
		t.Fatalf("startWith: %v", err)
	}
	defer session.Close()
	name := call.portName()
	wantArgs := []string{
		"-q",
		"-a", "file",
		"-r", "44100",
		"-O", "s16",
		"-T", "raw",
		"-o", "audio.file.name=/dev/fd/3",
		"-m", "alsa_seq",
		"-p", name,
		"-o", "midi.autoconnect=0",
		"-f", call.configPath,
		"--", sf,
	}
	if !reflect.DeepEqual(call.args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", call.args, wantArgs)
	}
	if len(call.cmd.ExtraFiles) != 1 {
		t.Fatalf("ExtraFiles = %v, want one descriptor", call.cmd.ExtraFiles)
	}
	// FluidSynth truncates what it opens, so it must never open stdout: the
	// child's descriptor 3 has to be the relay pipe. Look at it through the
	// child, because midi-kit closes its own copy of the pipe's write end
	// once the child runs.
	target, err := os.Readlink("/proc/" + strconv.Itoa(call.cmd.Process.Pid) + "/fd/3")
	if err != nil {
		t.Fatalf("inspecting the child's descriptor 3: %v", err)
	}
	if !strings.HasPrefix(target, "pipe:") {
		t.Fatalf("the child's descriptor 3 is %q, want the audio pipe rather than stdout", target)
	}
	if !strings.Contains(string(call.configData), "set synth.sample-rate 44100\nset audio.file.format s16\nset synth.audio-channels 1\n") {
		t.Fatalf("audio format not pinned in private config: %q", call.configData)
	}

	// Close returns only once every byte the child wrote reached stdout.
	session.Close()
	data, err := os.ReadFile(sink.Name())
	if err != nil {
		t.Fatalf("reading stdout stand-in: %v", err)
	}
	want := append(wavHeader(), []byte("PCM!")...)
	if !bytes.Equal(data, want) {
		t.Fatalf("stdout stand-in = %d bytes %x, want the WAV header followed by the child's PCM", len(data), data)
	}
	if call.cmd.ProcessState == nil || !call.cmd.ProcessState.Success() {
		t.Fatalf("child did not exit through quit: %v", call.cmd.ProcessState)
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestStartOutputStreamStopsSynthWhenStdoutIsGone(t *testing.T) {
	sf := writeSoundfont(t)
	env, call := testEnvironment(t, "ready-shell-audio-late")
	env.outs = func() ([]drivers.Out, error) {
		return []drivers.Out{&fakePort{name: "FLUID Synth:" + call.portName()}}, nil
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer func() { _ = reader.Close(); _ = writer.Close() }()
	env.stdout = func() *os.File { return writer }
	env.closeTimeout = 100 * time.Millisecond

	session, err := startWith(context.Background(), Options{SoundFont: sf, Output: "-"}, env)
	if err != nil {
		t.Fatalf("startWith: %v", err)
	}
	defer session.Close()
	_ = reader.Close() // The program that read the stream has exited.

	// The child's PCM arrives 300 ms later; the relay's write must fail.
	select {
	case <-session.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("synthesizer kept running after the stream's reader was gone")
	}
	err = session.ExitError()
	if err == nil {
		t.Fatalf("ExitError = nil after the stream could not be written; child state %v", call.cmd.ProcessState)
	}
	for _, want := range []string{"writing the audio stream to stdout", "broken pipe"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("ExitError = %q, want it to contain %q", err, want)
		}
	}
	if call.cmd.ProcessState == nil || call.cmd.ProcessState.Success() {
		t.Fatalf("child should have been killed once its audio could not be delivered: %v", call.cmd.ProcessState)
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestStartOutputStreamFailsWhenStdoutIsClosed(t *testing.T) {
	env, call := testEnvironment(t, "ready-shell")
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	_ = reader.Close()
	defer func() { _ = writer.Close() }()
	env.stdout = func() *os.File { return writer }

	_, err = startWith(context.Background(), Options{SoundFont: writeSoundfont(t), Output: "-"}, env)
	if err == nil || !strings.Contains(err.Error(), "writing the WAV header to stdout") {
		t.Fatalf("startWith returned %v, want a header write error", err)
	}
	if call.cmd.Process != nil {
		t.Fatal("FluidSynth must not start when the header cannot be written")
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestWAVHeader(t *testing.T) {
	want := []byte("RIFF\xff\xff\xff\xffWAVEfmt \x10\x00\x00\x00\x01\x00\x02\x00" +
		"\x44\xac\x00\x00\x10\xb1\x02\x00\x04\x00\x10\x00data\xff\xff\xff\xff")
	got := wavHeader()
	if !bytes.Equal(got, want) {
		t.Fatalf("wavHeader() = %x, want %x", got, want)
	}
}

// renderTimeline is a short two-event playback.
func renderTimeline() *timeline.Timeline {
	return &timeline.Timeline{Events: []timeline.Event{
		{At: 0, Msg: midi.NoteOn(0, 60, 100)},
		{At: time.Second, Msg: midi.NoteOff(0, 60)},
	}}
}

// renderEnvironment returns a test environment whose stand-in FluidSynth is
// told which file to write through the environment. The MIDI file handed to
// it is captured before midi-kit removes it.
func renderEnvironment(t *testing.T, mode string) (*startEnvironment, *commandCall, *[]byte) {
	t.Helper()
	env, call := testEnvironment(t, mode)
	var handedOver []byte
	command := env.command
	env.command = func(path string, args ...string) *exec.Cmd {
		cmd := command(path, args...)
		data, err := os.ReadFile(args[len(args)-1])
		if err != nil {
			t.Errorf("reading the MIDI file handed to FluidSynth: %v", err)
		}
		handedOver = data
		cmd.Env = append(cmd.Env, "MIDI_KIT_RENDER_OUTPUT="+argValue(args, "-F"))
		return cmd
	}
	return env, call, &handedOver
}

func TestRenderUsesFastRenderAndRemovesTemporaryMIDIFile(t *testing.T) {
	sf := writeSoundfont(t)
	env, call, handedOver := renderEnvironment(t, "render-write")
	out := filepath.Join(t.TempDir(), "song.wav")

	err := renderWith(context.Background(), Options{SoundFont: sf, BankSelect: "mma", Output: out}, renderTimeline(), 1, env)
	if err != nil {
		t.Fatalf("renderWith: %v", err)
	}
	if call.path != "/usr/bin/fluidsynth" {
		t.Fatalf("command path = %q", call.path)
	}
	wantHead := []string{"-q", "-ni", "-r", "44100", "-O", "s16", "-F", out, "-o", "synth.midi-bank-select=mma", "--", sf}
	if len(call.args) != len(wantHead)+1 || !reflect.DeepEqual(call.args[:len(wantHead)], wantHead) {
		t.Fatalf("args = %#v, want %#v followed by the temporary MIDI file", call.args, wantHead)
	}
	temp := call.args[len(wantHead)]
	if filepath.Dir(temp) != env.configDir || !strings.HasPrefix(filepath.Base(temp), "midi-kit-") || filepath.Ext(temp) != ".mid" {
		t.Fatalf("temporary MIDI file = %q, want a private file in %q", temp, env.configDir)
	}
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Fatalf("temporary MIDI file still exists after the render: %v", err)
	}

	// FluidSynth receives exactly the playback: one track, the tempo, both events.
	s, err := smf.ReadFrom(bytes.NewReader(*handedOver))
	if err != nil {
		t.Fatalf("the handed-over file is not a MIDI file: %v", err)
	}
	if len(s.Tracks) != 1 || len(s.Tracks[0]) != 4 {
		t.Fatalf("handed-over file has %d messages in %d tracks, want 4 in 1", len(s.Tracks[0]), len(s.Tracks))
	}
	if got := string(s.Tracks[0][1].Message); got != string(midi.NoteOn(0, 60, 100)) {
		t.Fatalf("first event = % X, want the note-on", got)
	}
	if s.Tracks[0][2].Delta != 1920 {
		t.Fatalf("note-off delta = %d ticks, want 1920 (one second)", s.Tracks[0][2].Delta)
	}
	if data, err := os.ReadFile(out); err != nil || len(data) == 0 {
		t.Fatalf("output file after the render: %q, %v", data, err)
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestRenderOmitsBankSelectWhenUnset(t *testing.T) {
	sf := writeSoundfont(t)
	env, call, _ := renderEnvironment(t, "render-write")
	out := filepath.Join(t.TempDir(), "song.flac")

	if err := renderWith(context.Background(), Options{SoundFont: sf, Output: out}, renderTimeline(), 1, env); err != nil {
		t.Fatalf("renderWith: %v", err)
	}
	wantHead := []string{"-q", "-ni", "-r", "44100", "-O", "s16", "-F", out, "--", sf}
	if len(call.args) != len(wantHead)+1 || !reflect.DeepEqual(call.args[:len(wantHead)], wantHead) {
		t.Fatalf("args = %#v, want %#v followed by the temporary MIDI file", call.args, wantHead)
	}
	for _, arg := range call.args {
		if strings.HasPrefix(arg, "synth.midi-bank-select") {
			t.Fatalf("bank mode passed without --bank-select: %#v", call.args)
		}
	}
}

func TestRenderFailsWhenNoAudioWasWritten(t *testing.T) {
	sf := writeSoundfont(t)
	env, _, _ := renderEnvironment(t, "exit-now")
	out := filepath.Join(t.TempDir(), "song.wav")

	err := renderWith(context.Background(), Options{SoundFont: sf, Output: out}, renderTimeline(), 1, env)
	if err == nil || !strings.Contains(err.Error(), "wrote no audio") || !strings.Contains(err.Error(), out) {
		t.Fatalf("renderWith = %v, want an error naming the missing output %s", err, out)
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestRenderReportsFluidSynthFailure(t *testing.T) {
	sf := writeSoundfont(t)
	env, _, _ := renderEnvironment(t, "render-fail")
	out := filepath.Join(t.TempDir(), "song.wav")

	err := renderWith(context.Background(), Options{SoundFont: sf, Output: out}, renderTimeline(), 1, env)
	if err == nil || !strings.Contains(err.Error(), "rendering "+out) || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("renderWith = %v, want the exit status of FluidSynth", err)
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestRenderCancelRemovesIncompleteOutput(t *testing.T) {
	sf := writeSoundfont(t)
	env, call, _ := renderEnvironment(t, "render-write-slow")
	out := filepath.Join(t.TempDir(), "song.wav")

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	err := renderWith(ctx, Options{SoundFont: sf, Output: out}, renderTimeline(), 1, env)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("renderWith = %v, want context.Canceled", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Fatalf("incomplete output still exists after the cancel: %v", statErr)
	}
	if call.cmd == nil || call.cmd.ProcessState == nil {
		t.Fatal("child process was not reaped after the cancel")
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestRenderNeedsAnOutputFile(t *testing.T) {
	for _, output := range []string{"", "-"} {
		env, call, _ := renderEnvironment(t, "render-write")
		err := renderWith(context.Background(), Options{SoundFont: writeSoundfont(t), Output: output}, renderTimeline(), 1, env)
		if err == nil || !strings.Contains(err.Error(), "needs an output file") {
			t.Fatalf("renderWith with output %q = %v, want it refused", output, err)
		}
		if call.cmd != nil {
			t.Fatalf("FluidSynth started for output %q", output)
		}
		assertConfigDirEmpty(t, env.configDir)
	}
}

func TestRenderMissingDependency(t *testing.T) {
	env, call, _ := renderEnvironment(t, "render-write")
	env.lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	out := filepath.Join(t.TempDir(), "song.wav")

	err := renderWith(context.Background(), Options{SoundFont: writeSoundfont(t), Output: out}, renderTimeline(), 1, env)
	if err == nil || !strings.Contains(err.Error(), "fluidsynth") {
		t.Fatalf("renderWith without fluidsynth = %v, want an install hint", err)
	}
	if call.cmd != nil {
		t.Fatal("command must not start when fluidsynth is missing")
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestStartRequiresReadyMarkerBeforePort(t *testing.T) {
	sf := writeSoundfont(t)
	env, call := testEnvironment(t, "no-marker")
	env.outs = func() ([]drivers.Out, error) {
		// The port is visible immediately, but audio never became ready.
		return []drivers.Out{&fakePort{name: "FLUID Synth:" + call.portName()}}, nil
	}
	env.startupTimeout = 120 * time.Millisecond
	env.pollInterval = 5 * time.Millisecond
	env.closeTimeout = 100 * time.Millisecond

	started := time.Now()
	session, err := startWith(context.Background(), Options{SoundFont: sf}, env)
	if session != nil {
		t.Fatal("startWith returned a session without the readiness marker")
	}
	if err == nil {
		t.Fatal("startWith succeeded without the readiness marker")
	}
	if !strings.Contains(err.Error(), "become ready") {
		t.Fatalf("error = %q, want readiness timeout", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("startup cleanup took %s, want bounded cleanup", elapsed)
	}
	if call.cmd == nil || call.cmd.ProcessState == nil {
		t.Fatal("child process was not reaped after startup failure")
	}
	if err := syscall.Kill(call.cmd.Process.Pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("child pid still exists after cleanup: %v", err)
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestStartTimesOutWaitingForPortAfterReady(t *testing.T) {
	sf := writeSoundfont(t)
	env, call := testEnvironment(t, "ready-shell")
	env.outs = func() ([]drivers.Out, error) {
		return []drivers.Out{&fakePort{name: "Midi Through Port-0 14:0"}}, nil
	}
	env.startupTimeout = 120 * time.Millisecond
	env.pollInterval = 5 * time.Millisecond
	env.closeTimeout = 100 * time.Millisecond

	_, err := startWith(context.Background(), Options{SoundFont: sf}, env)
	if err == nil {
		t.Fatal("startWith succeeded without the private port")
	}
	if !strings.Contains(err.Error(), "waiting for the FluidSynth MIDI port") {
		t.Fatalf("error = %q, want port timeout", err)
	}
	if !strings.Contains(err.Error(), call.portName()) {
		t.Fatalf("error = %q, want generated port name %q", err, call.portName())
	}
	if call.cmd == nil || call.cmd.ProcessState == nil {
		t.Fatal("child process was not reaped after startup failure")
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestStartReportsUnexpectedZeroExit(t *testing.T) {
	sf := writeSoundfont(t)
	env, call := testEnvironment(t, "ready-exit-after")
	env.outs = func() ([]drivers.Out, error) {
		name := call.portName()
		if name == "" {
			return nil, errors.New("port name not captured")
		}
		return []drivers.Out{&fakePort{name: "FLUID Synth (999):" + name + " 128:0"}}, nil
	}

	session, err := startWith(context.Background(), Options{SoundFont: sf}, env)
	if err != nil {
		t.Fatalf("startWith: %v", err)
	}
	defer session.Close()

	select {
	case <-session.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("Done was not closed after unexpected exit")
	}
	err = session.ExitError()
	if err == nil {
		t.Fatal("ExitError = nil after unexpected exit with status 0")
	}
	for _, want := range []string{"exited unexpectedly", "status 0"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("ExitError = %q, want it to contain %q", err, want)
		}
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestCloseFallsBackToKill(t *testing.T) {
	sf := writeSoundfont(t)
	env, call := testEnvironment(t, "ready-shell-ignore-quit")
	env.outs = func() ([]drivers.Out, error) {
		return []drivers.Out{&fakePort{name: "FLUID Synth:" + call.portName()}}, nil
	}
	env.closeTimeout = 100 * time.Millisecond

	session, err := startWith(context.Background(), Options{SoundFont: sf}, env)
	if err != nil {
		t.Fatalf("startWith: %v", err)
	}

	started := time.Now()
	session.Close()
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("Close took %s, want bounded force kill", elapsed)
	}
	select {
	case <-session.Done():
	case <-time.After(time.Second):
		t.Fatal("Done was not closed after force kill")
	}
	if err := session.ExitError(); err != nil {
		t.Fatalf("ExitError after intentional Close = %v", err)
	}
	if call.cmd.ProcessState == nil || call.cmd.ProcessState.Success() {
		t.Fatalf("child should have been killed after ignoring quit: %v", call.cmd.ProcessState)
	}
	if err := syscall.Kill(call.cmd.Process.Pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("child pid still exists after force kill: %v", err)
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestStartCancelReapsChild(t *testing.T) {
	sf := writeSoundfont(t)
	env, call := testEnvironment(t, "ignore-eof")
	env.outs = func() ([]drivers.Out, error) {
		return []drivers.Out{&fakePort{name: "FLUID Synth:" + call.portName()}}, nil
	}
	env.startupTimeout = 5 * time.Second
	env.closeTimeout = 100 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(40 * time.Millisecond)
		cancel()
	}()

	_, err := startWith(ctx, Options{SoundFont: sf}, env)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if call.cmd == nil || call.cmd.ProcessState == nil {
		t.Fatal("child process was not reaped after cancel")
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestPrivateConfigRemovedWhenStartFails(t *testing.T) {
	sf := writeSoundfont(t)
	env, _ := testEnvironment(t, "ready-shell")
	env.command = func(string, ...string) *exec.Cmd {
		return exec.Command(filepath.Join(env.configDir, "does-not-exist"))
	}

	_, err := startWith(context.Background(), Options{SoundFont: sf}, env)
	if err == nil {
		t.Fatal("startWith succeeded with an unstartable command")
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestStartMissingDependency(t *testing.T) {
	env, call := testEnvironment(t, "ready-shell")
	env.lookPath = func(string) (string, error) { return "", exec.ErrNotFound }

	_, err := startWith(context.Background(), Options{}, env)
	if err == nil {
		t.Fatal("startWith succeeded without fluidsynth")
	}
	for _, want := range []string{"fluidsynth", "PATH", "Install"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
	if call.cmd != nil {
		t.Fatal("command must not start when fluidsynth is missing")
	}
	assertConfigDirEmpty(t, env.configDir)
}

func TestSoundfontResolution(t *testing.T) {
	t.Run("missing override", func(t *testing.T) {
		env, call := testEnvironment(t, "ready-shell")
		missing := filepath.Join(t.TempDir(), "absent.sf2")
		_, err := startWith(context.Background(), Options{SoundFont: missing}, env)
		if err == nil {
			t.Fatal("startWith accepted a missing SoundFont")
		}
		if !strings.Contains(err.Error(), missing) || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("error = %q, want absolute missing path", err)
		}
		if call.cmd != nil {
			t.Fatal("command must not start with an invalid SoundFont")
		}
		assertConfigDirEmpty(t, env.configDir)
	})

	t.Run("directory override", func(t *testing.T) {
		env, _ := testEnvironment(t, "ready-shell")
		dir := t.TempDir()
		_, err := startWith(context.Background(), Options{SoundFont: dir}, env)
		if err == nil || !strings.Contains(err.Error(), "is a directory") {
			t.Fatalf("error = %v, want directory rejection", err)
		}
		assertConfigDirEmpty(t, env.configDir)
	})

	t.Run("no defaults found", func(t *testing.T) {
		env, _ := testEnvironment(t, "ready-shell")
		env.defaults = []string{"/nonexistent/a.sf2", "/nonexistent/b.sf2"}
		_, err := startWith(context.Background(), Options{}, env)
		if err == nil {
			t.Fatal("startWith succeeded without any SoundFont")
		}
		for _, want := range []string{"/nonexistent/a.sf2", "/nonexistent/b.sf2", "--soundfont PATH"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error = %q, want it to contain %q", err, want)
			}
		}
		assertConfigDirEmpty(t, env.configDir)
	})

	t.Run("relative override becomes absolute", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		if err := os.WriteFile("relative.sf2", []byte("RIFF....sfbk"), 0o644); err != nil {
			t.Fatalf("writing SoundFont: %v", err)
		}
		env, call := testEnvironment(t, "ready-shell")
		env.outs = func() ([]drivers.Out, error) {
			return []drivers.Out{&fakePort{name: "FLUID Synth:" + call.portName()}}, nil
		}

		session, err := startWith(context.Background(), Options{SoundFont: "relative.sf2"}, env)
		if err != nil {
			t.Fatalf("startWith: %v", err)
		}
		want := filepath.Join(dir, "relative.sf2")
		if got := call.args[len(call.args)-1]; got != want {
			t.Fatalf("soundfont argument = %q, want %q", got, want)
		}
		session.Close()
		assertConfigDirEmpty(t, env.configDir)
	})
}

func TestMatchPortRequiresCompleteUniqueToken(t *testing.T) {
	name := "midi-kit-4242-1"
	decorated := &fakePort{name: "FLUID Synth (4242):" + name + " 128:0"}
	midicat := &fakePort{name: "FLUID Synth (4242):" + name + ":0"}
	tests := []struct {
		label string
		ports []drivers.Out
		want  drivers.Out
	}{
		{
			label: "rtmidi decorated",
			ports: []drivers.Out{
				&fakePort{name: "Midi Through Port-0 14:0"},
				decorated,
			},
			want: decorated,
		},
		{
			label: "midicat decorated",
			ports: []drivers.Out{midicat},
			want:  midicat,
		},
		{
			label: "longer counter",
			ports: []drivers.Out{&fakePort{name: "FLUID Synth (4242):" + name + "0 128:0"}},
			want:  nil,
		},
		{
			label: "embedded prefix",
			ports: []drivers.Out{&fakePort{name: "x" + name + " 128:0"}},
			want:  nil,
		},
		{
			label: "token followed by suffix",
			ports: []drivers.Out{&fakePort{name: name + "-extra 128:0"}},
			want:  nil,
		},
		{
			label: "midi through only",
			ports: []drivers.Out{&fakePort{name: "Midi Through Port-0 14:0"}},
			want:  nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			if got := matchPort(tt.ports, name); got != tt.want {
				t.Fatalf("matchPort = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReadyWriterRequiresExactEchoResponse(t *testing.T) {
	const marker = "midi-kit-4242-1-ready"
	tests := []struct {
		label  string
		writes []string
		ready  bool
	}{
		{label: "plain response", writes: []string{marker + "\n"}, ready: true},
		{label: "prompt response", writes: []string{"> " + marker + "\n"}, ready: true},
		{label: "split response", writes: []string{"> midi-kit-4242-1-", "ready\n"}, ready: true},
		{label: "command echo", writes: []string{"echo " + marker + "\n"}, ready: false},
		{label: "prompted command echo", writes: []string{"> echo " + marker + "\n"}, ready: false},
	}
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			w := newReadyWriter(marker)
			for _, chunk := range tt.writes {
				if _, err := w.Write([]byte(chunk)); err != nil {
					t.Fatalf("Write: %v", err)
				}
			}
			select {
			case <-w.Ready():
				if !tt.ready {
					t.Fatal("writer reported ready for a non-response line")
				}
			default:
				if tt.ready {
					t.Fatal("writer did not report ready for the echo response")
				}
			}
		})
	}
}

func TestSupported(t *testing.T) {
	if !Supported() {
		t.Fatal("Supported() = false on Linux")
	}
}
