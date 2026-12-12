package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jason/midi-kit/internal/driver"
)

// These tests run the real entry point in a child process. The child gets an
// empty PATH so it can never find or start FluidSynth by accident.
const (
	cliHelperEnv     = "MIDI_KIT_REGRESSION_HELPER"
	cliHelperArgsEnv = "MIDI_KIT_REGRESSION_HELPER_ARGS"
	cliHelperTimeout = 30 * time.Second
)

var demoFile = filepath.Join("testdata", "demo.mid")

// TestCLIHelperProcess is not a real test. It is the guarded re-exec target
// that calls main, so the parent can observe main's process exit code and
// stdout/stderr independently.
func TestCLIHelperProcess(t *testing.T) {
	if os.Getenv(cliHelperEnv) != "1" {
		t.Skip("re-exec helper process")
	}

	var args []string
	if err := json.Unmarshal([]byte(os.Getenv(cliHelperArgsEnv)), &args); err != nil {
		fmt.Fprintf(os.Stderr, "midi-kit test helper: decoding arguments: %v\n", err)
		os.Exit(96)
	}
	if capture := os.Getenv(testCaptureFileEnv); capture != "" {
		if err := installTestCaptureDriver(capture); err != nil {
			fmt.Fprintf(os.Stderr, "midi-kit test helper: installing MIDI capture output: %v\n", err)
			os.Exit(96)
		}
	}
	os.Args = append([]string{"midi-kit"}, args...)
	main()
}

type cliResult struct {
	stdout string
	stderr string
	code   int
}

func (r cliResult) dump() string {
	return fmt.Sprintf("exit code: %d\nstdout:\n%s\nstderr:\n%s", r.code, r.stdout, r.stderr)
}

func runCLI(t *testing.T, args ...string) cliResult {
	t.Helper()

	payload, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("encoding CLI arguments: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliHelperTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCLIHelperProcess$")
	// os/exec removes duplicate environment keys in favor of the last one, so
	// the appended overrides shadow any inherited values.
	cmd.Env = append(os.Environ(),
		cliHelperEnv+"=1",
		cliHelperArgsEnv+"="+string(payload),
		"PATH="+t.TempDir(),
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	code := 0
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			t.Fatalf("CLI helper exceeded %s\nstdout:\n%s\nstderr:\n%s", cliHelperTimeout, stdout.String(), stderr.String())
		}
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("running CLI helper: %v", err)
		}
		code = exitErr.ExitCode()
	}

	return cliResult{stdout: stdout.String(), stderr: stderr.String(), code: code}
}

func requireExit(t *testing.T, result cliResult, want int) {
	t.Helper()
	if result.code != want {
		t.Fatalf("exit code = %d, want %d\n%s", result.code, want, result.dump())
	}
}

func requireStdoutEmpty(t *testing.T, result cliResult) {
	t.Helper()
	if result.stdout != "" {
		t.Fatalf("stdout is not empty\n%s", result.dump())
	}
}

func requireStderrEmpty(t *testing.T, result cliResult) {
	t.Helper()
	if result.stderr != "" {
		t.Fatalf("stderr is not empty\n%s", result.dump())
	}
}

func requireStdoutContains(t *testing.T, result cliResult, want string) {
	t.Helper()
	if !strings.Contains(result.stdout, want) {
		t.Fatalf("stdout does not contain %q\n%s", want, result.dump())
	}
}

func requireStdoutNotContains(t *testing.T, result cliResult, unwanted string) {
	t.Helper()
	if strings.Contains(result.stdout, unwanted) {
		t.Fatalf("stdout unexpectedly contains %q\n%s", unwanted, result.dump())
	}
}

func requireStderrContains(t *testing.T, result cliResult, want string) {
	t.Helper()
	if !strings.Contains(result.stderr, want) {
		t.Fatalf("stderr does not contain %q\n%s", want, result.dump())
	}
}

func requireStderrContainsFold(t *testing.T, result cliResult, want string) {
	t.Helper()
	if !strings.Contains(strings.ToLower(result.stderr), strings.ToLower(want)) {
		t.Fatalf("stderr does not contain %q (case-insensitive)\n%s", want, result.dump())
	}
}

func requireStdoutLine(t *testing.T, result cliResult, pattern string) {
	t.Helper()
	re := regexp.MustCompile(pattern)
	if !re.MatchString(result.stdout) {
		t.Fatalf("stdout has no line matching %q\n%s", pattern, result.dump())
	}
}

// requireRootUsage checks the documented commands and file argument without
// pinning the hand-written usage layout.
func requireRootUsage(t *testing.T, result cliResult) {
	t.Helper()
	for _, want := range []string{"info", "tracks", "play", "ports", "file.mid"} {
		requireStdoutContains(t, result, want)
	}
}

type cliErrorCase struct {
	name   string
	args   []string
	stderr []string // case-insensitive diagnostics
}

// runCLIErrorCases covers the common contract for usage, flag and playback
// option errors: exit 1, empty stdout and a diagnostic on stderr.
func runCLIErrorCases(t *testing.T, cases []cliErrorCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := runCLI(t, tc.args...)
			requireExit(t, result, 1)
			requireStdoutEmpty(t, result)
			if strings.TrimSpace(result.stderr) == "" {
				t.Fatalf("stderr is empty\n%s", result.dump())
			}
			for _, want := range tc.stderr {
				requireStderrContainsFold(t, result, want)
			}
		})
	}
}

func TestCLIRootHelp(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"-h"}, {"--help"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			result := runCLI(t, args...)
			requireExit(t, result, 0)
			requireStderrEmpty(t, result)
			requireRootUsage(t, result)
			requireStdoutContains(t, result, "--version")
		})
	}
}

func TestCLIVersion(t *testing.T) {
	data, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("reading VERSION: %v", err)
	}
	if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(\r?\n)?$`).Match(data) {
		t.Fatalf("VERSION = %q; want MAJOR.MINOR.PATCH on one line", data)
	}
	want := "midi-kit version " + strings.TrimSpace(string(data)) + "\n"

	for _, arg := range []string{"version", "--version", "-v"} {
		t.Run(arg, func(t *testing.T) {
			result := runCLI(t, arg)
			requireExit(t, result, 0)
			requireStderrEmpty(t, result)
			if result.stdout != want {
				t.Fatalf("stdout = %q, want %q", result.stdout, want)
			}
		})
	}
}

func TestCLIRootNoArguments(t *testing.T) {
	result := runCLI(t)
	requireExit(t, result, 2)
	requireStderrEmpty(t, result)
	requireRootUsage(t, result)
}

func TestCLIUnknownCommand(t *testing.T) {
	for _, arg := range []string{"bogus", "--bogus"} {
		t.Run(arg, func(t *testing.T) {
			result := runCLI(t, arg)
			requireExit(t, result, 2)
			requireRootUsage(t, result)
			requireStderrContains(t, result, strings.TrimLeft(arg, "-"))
			requireStderrContainsFold(t, result, "unknown")
			requireStderrContainsFold(t, result, "command")
		})
	}
}

func TestCLICommandHelp(t *testing.T) {
	cases := []struct {
		command    string
		hasFileArg bool
		playFlag   []string
		extra      []string
	}{
		{
			command:    "info",
			hasFileArg: true,
		},
		{
			command:    "tracks",
			hasFileArg: true,
		},
		{
			command: "ports",
		},
		{
			command: "version",
		},
		{
			command:    "play",
			hasFileArg: true,
			playFlag: []string{
				"port", "soundfont", "bank-select", "tracks",
				"speed", "dry-run", "verbose", "limit",
			},
			extra: []string{
				"directory", "top-level", "filename order", ".midi",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			result := runCLI(t, tc.command, "-h")
			requireExit(t, result, 0)
			requireStdoutEmpty(t, result)
			requireStderrContains(t, result, tc.command)
			if tc.hasFileArg {
				requireStderrContains(t, result, "file.mid")
			}
			for _, flagName := range tc.playFlag {
				requireStderrContains(t, result, flagName)
			}
			for _, want := range tc.extra {
				requireStderrContains(t, result, want)
			}
		})
	}
}

func TestCLIArgumentErrors(t *testing.T) {
	runCLIErrorCases(t, []cliErrorCase{
		{
			name:   "info missing argument",
			args:   []string{"info"},
			stderr: []string{"info", "file.mid"},
		},
		{
			name:   "info extra arguments",
			args:   []string{"info", demoFile, demoFile},
			stderr: []string{"info", "file.mid"},
		},
		{
			name:   "tracks missing argument",
			args:   []string{"tracks"},
			stderr: []string{"tracks", "file.mid"},
		},
		{
			name:   "tracks extra arguments",
			args:   []string{"tracks", demoFile, demoFile},
			stderr: []string{"tracks", "file.mid"},
		},
		{
			name:   "play missing argument",
			args:   []string{"play"},
			stderr: []string{"play", "file.mid"},
		},
		{
			name:   "play extra arguments",
			args:   []string{"play", "--dry-run", demoFile, demoFile},
			stderr: []string{"play", "file.mid"},
		},
		{
			name:   "play flags after filename are rejected",
			args:   []string{"play", demoFile, "--dry-run"},
			stderr: []string{"play", "file.mid"},
		},
		{
			name:   "ports extra arguments",
			args:   []string{"ports", "extra"},
			stderr: []string{"ports", "argument"},
		},
		{
			name:   "version extra arguments",
			args:   []string{"version", "extra"},
			stderr: []string{"version takes no arguments"},
		},
	})
}

func TestCLIInvalidFlags(t *testing.T) {
	runCLIErrorCases(t, []cliErrorCase{
		{
			name:   "info unknown flag",
			args:   []string{"info", "--bogus", demoFile},
			stderr: []string{"bogus", "flag"},
		},
		{
			name:   "tracks unknown flag",
			args:   []string{"tracks", "--bogus", demoFile},
			stderr: []string{"bogus", "flag"},
		},
		{
			name:   "ports unknown flag",
			args:   []string{"ports", "--bogus"},
			stderr: []string{"bogus", "flag"},
		},
		{
			name:   "play unknown flag",
			args:   []string{"play", "--bogus", demoFile},
			stderr: []string{"bogus", "flag"},
		},
		{
			name:   "play missing flag value",
			args:   []string{"play", "--tracks"},
			stderr: []string{"tracks", "flag", "argument"},
		},
		{
			name:   "play invalid speed value",
			args:   []string{"play", "--speed", "fast", demoFile},
			stderr: []string{"speed", "fast", "invalid", "value"},
		},
		{
			name:   "play invalid limit value",
			args:   []string{"play", "--limit", "many", demoFile},
			stderr: []string{"limit", "many", "invalid", "value"},
		},
	})
}

func TestCLIInfoDemo(t *testing.T) {
	result := runCLI(t, "info", demoFile)
	requireExit(t, result, 0)
	requireStderrEmpty(t, result)

	for _, pattern := range []string{
		`(?m)^File[ \t]+` + regexp.QuoteMeta(demoFile) + `$`,
		`(?m)^Format[ \t]+1 \(multi-track, synchronous\)$`,
		`(?m)^Tracks[ \t]+4$`,
		`(?m)^Division[ \t]+480 ticks per quarter note$`,
		`(?m)^Duration[ \t]+0:08\.0$`,
		`(?m)^Tempo[ \t]+120\.0 BPM$`,
		`(?m)^Time signature[ \t]+4/4$`,
	} {
		requireStdoutLine(t, result, pattern)
	}
}

func TestCLITracksDemo(t *testing.T) {
	result := runCLI(t, "tracks", demoFile)
	requireExit(t, result, 0)
	requireStderrEmpty(t, result)

	for _, pattern := range []string{
		`(?m)^#[ \t]+NAME[ \t]+CHANNELS[ \t]+PROGRAMS[ \t]+NOTES[ \t]+EVENTS[ \t]+END$`,
		`(?m)^0[ \t]+Demo Song[ \t]+—[ \t]+—[ \t]+0[ \t]+4[ \t]+0:08\.0$`,
		`(?m)^1[ \t]+Piano[ \t]+1[ \t]+0 AcousticGrandPiano[ \t]+13[ \t]+30[ \t]+0:08\.0$`,
		`(?m)^2[ \t]+Bass[ \t]+2[ \t]+33 ElectricBassFinger[ \t]+8[ \t]+19[ \t]+0:08\.0$`,
		`(?m)^3[ \t]+Strings[ \t]+3[ \t]+48 StringEnsemble1[ \t]+4[ \t]+11[ \t]+0:08\.0$`,
		`(?m)^1 \(multi-track, synchronous\) · 4 tracks · 0:08\.0$`,
	} {
		requireStdoutLine(t, result, pattern)
	}
}

func TestCLIPlayDryRun(t *testing.T) {
	t.Run("all tracks", func(t *testing.T) {
		result := runCLI(t, "play", "--dry-run", demoFile)
		requireExit(t, result, 0)
		requireStderrEmpty(t, result)
		requireStdoutContains(t, result, "Selected tracks: 0,1,2,3")
		requireStdoutContains(t, result, "Playable events: 54 · duration 0:08.0")
		requireStdoutLine(t, result, `(?m)^TIME[ \t]+TRK[ \t]+MESSAGE$`)
		requireStdoutLine(t, result, `(?m)^[ \t]*0\.000s[ \t]+1[ \t]+program[ \t]+ch[ \t]+1[ \t]+0 AcousticGrandPiano$`)
		requireStdoutNotContains(t, result, "more events")
	})

	t.Run("selected tracks and limit", func(t *testing.T) {
		result := runCLI(t, "play", "--dry-run", "--tracks", "1,3", "--limit", "1", demoFile)
		requireExit(t, result, 0)
		requireStderrEmpty(t, result)
		requireStdoutContains(t, result, "Selected tracks: 1,3")
		requireStdoutContains(t, result, "Playable events: 37 · duration 0:08.0")
		requireStdoutLine(t, result, `(?m)^[ \t]*0\.000s[ \t]+1[ \t]+program[ \t]+ch[ \t]+1[ \t]+0 AcousticGrandPiano$`)
		requireStdoutContains(t, result, "36 more events")
	})

	t.Run("limit zero shows all events", func(t *testing.T) {
		result := runCLI(t, "play", "--dry-run", "--limit", "0", demoFile)
		requireExit(t, result, 0)
		requireStderrEmpty(t, result)
		requireStdoutContains(t, result, "Playable events: 54 · duration 0:08.0")
		requireStdoutNotContains(t, result, "more events")
		requireStdoutLine(t, result, `(?m)^[ \t]*7\.969s[ \t]+2[ \t]+note off[ \t]+ch[ \t]+2[ \t]+C3[ \t]*$`)
	})

	t.Run("inline values range and verbose", func(t *testing.T) {
		result := runCLI(t, "play", "--dry-run=true", "--tracks=1-3", "--limit=2", "--verbose=true", "--speed=2", demoFile)
		requireExit(t, result, 0)
		requireStderrEmpty(t, result)
		requireStdoutContains(t, result, "Selected tracks: 1,2,3")
		requireStdoutContains(t, result, "Playable events: 54 · duration 0:08.0")
		requireStdoutContains(t, result, "52 more events")
	})

	t.Run("bank select and soundfont need no synthesizer", func(t *testing.T) {
		missingSoundFont := filepath.Join(t.TempDir(), "missing.sf2")
		result := runCLI(t, "play", "--dry-run", "--soundfont", missingSoundFont, "--bank-select", "mma", demoFile)
		requireExit(t, result, 0)
		requireStderrEmpty(t, result)
		requireStdoutContains(t, result, "Selected tracks: 0,1,2,3")
		requireStdoutContains(t, result, "Playable events: 54 · duration 0:08.0")
	})

	t.Run("delimiter before file", func(t *testing.T) {
		result := runCLI(t, "play", "--dry-run", "--", demoFile)
		requireExit(t, result, 0)
		requireStderrEmpty(t, result)
		requireStdoutContains(t, result, "Selected tracks: 0,1,2,3")
		requireStdoutContains(t, result, "Playable events: 54 · duration 0:08.0")
	})

	t.Run("file without .mid extension", func(t *testing.T) {
		data, err := os.ReadFile(demoFile)
		if err != nil {
			t.Fatalf("reading %s: %v", demoFile, err)
		}
		path := filepath.Join(t.TempDir(), "song")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}

		result := runCLI(t, "play", "--dry-run", path)
		requireExit(t, result, 0)
		requireStderrEmpty(t, result)
		requireStdoutContains(t, result, "Selected tracks: 0,1,2,3")
		requireStdoutContains(t, result, "Playable events: 54 · duration 0:08.0")
	})
}

func TestCLIPlayOptionErrors(t *testing.T) {
	runCLIErrorCases(t, []cliErrorCase{
		{
			name:   "track out of range",
			args:   []string{"play", "--dry-run", "--tracks", "9", demoFile},
			stderr: []string{"9", "out of range", "4 tracks"},
		},
		{
			name:   "empty track number",
			args:   []string{"play", "--dry-run", "--tracks", "1,,3", demoFile},
			stderr: []string{"1,,3", "empty track"},
		},
		{
			name:   "reversed track range",
			args:   []string{"play", "--dry-run", "--tracks", "3-1", demoFile},
			stderr: []string{"3-1", "invalid", "track range"},
		},
		{
			name:   "invalid track number",
			args:   []string{"play", "--dry-run", "--tracks", "piano", demoFile},
			stderr: []string{"piano", "invalid track"},
		},
		{
			name:   "zero speed",
			args:   []string{"play", "--dry-run", "--speed=0", demoFile},
			stderr: []string{"speed", "positive"},
		},
		{
			name:   "negative speed",
			args:   []string{"play", "--dry-run", "--speed=-1", demoFile},
			stderr: []string{"speed", "positive"},
		},
		{
			name:   "NaN speed",
			args:   []string{"play", "--dry-run", "--speed=NaN", demoFile},
			stderr: []string{"speed", "positive"},
		},
		{
			name:   "negative limit",
			args:   []string{"play", "--dry-run", "--limit=-1", demoFile},
			stderr: []string{"limit", "0"},
		},
		{
			name:   "invalid bank select mode",
			args:   []string{"play", "--dry-run", "--bank-select=not-a-mode", demoFile},
			stderr: []string{"bank-select", "not-a-mode", "invalid"},
		},
		{
			name:   "soundfont with explicit port",
			args:   []string{"play", "--port", "0", "--soundfont", "test.sf2", demoFile},
			stderr: []string{"soundfont", "port"},
		},
		{
			name:   "bank select with explicit port",
			args:   []string{"play", "--port", "0", "--bank-select", "mma", demoFile},
			stderr: []string{"bank-select", "port"},
		},
	})
}

func TestCLIPortsWithoutDriver(t *testing.T) {
	if driver.Active() {
		t.Skip("MIDI driver is compiled in")
	}

	result := runCLI(t, "ports")
	requireExit(t, result, 0)
	requireStderrEmpty(t, result)
	requireStdoutContains(t, result, "Driver: none")
	requireStdoutContains(t, result, "No MIDI port driver is compiled in")
	requireStdoutContains(t, result, "simulate playback (--dry-run)")
	requireStdoutContains(t, result, "Rebuild with RtMidi")
}
