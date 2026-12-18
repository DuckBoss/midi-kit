package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jason/midi-kit/internal/driver"
	"github.com/jason/midi-kit/internal/synth"
)

func TestPlayDryRunDoesNotRequireSynth(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	code := run([]string{
		"play", "--dry-run", "--tracks", "1,3", "--limit", "1",
		"--soundfont", filepath.Join(dir, "missing.sf2"), "--bank-select", "mma", "testdata/demo.mid",
	})
	if code != 0 {
		t.Fatalf("play dry run exited with %d, want 0", code)
	}
}

func TestPlayRejectsSoundFontWithExplicitPort(t *testing.T) {
	err := (playOptions{
		Port:  "0",
		Synth: synth.Options{SoundFont: "test.sf2"},
		Speed: 1,
		Limit: 200,
	}).validate()
	if err == nil || !strings.Contains(err.Error(), "--soundfont cannot be used with --port") {
		t.Fatalf("validate returned %v; want a flag conflict", err)
	}
}

func TestPlayRejectsBankSelectWithExplicitPort(t *testing.T) {
	err := (playOptions{
		Port:  "0",
		Synth: synth.Options{BankSelect: "mma"},
		Speed: 1,
		Limit: 200,
	}).validate()
	if err == nil || !strings.Contains(err.Error(), "--bank-select cannot be used with --port") {
		t.Fatalf("validate returned %v; want a flag conflict", err)
	}
}

func TestPlayRejectsInvalidBankSelect(t *testing.T) {
	err := (playOptions{
		Synth: synth.Options{BankSelect: "not-a-mode"},
		Speed: 1,
		Limit: 200,
	}).validate()
	if err == nil || !strings.Contains(err.Error(), "--bank-select: invalid mode") {
		t.Fatalf("validate returned %v; want invalid bank mode error", err)
	}
}

func TestPlayRejectsOutputWithExplicitPort(t *testing.T) {
	err := (playOptions{
		Port:   "0",
		Output: "song.wav",
		Speed:  1,
		Limit:  200,
	}).validate()
	if err == nil || !strings.Contains(err.Error(), "--output cannot be used with --port") {
		t.Fatalf("validate returned %v; want a flag conflict", err)
	}
}

func TestPlayRejectsOutputWithDryRun(t *testing.T) {
	err := (playOptions{
		DryRun: true,
		Output: "-",
		Speed:  1,
		Limit:  200,
	}).validate()
	if err == nil || !strings.Contains(err.Error(), "--output cannot be used with --dry-run") {
		t.Fatalf("validate returned %v; want a flag conflict", err)
	}
}

func TestPlayRejectsOutputWithoutAutomaticPlayback(t *testing.T) {
	if synth.Supported() && driver.Active() {
		t.Skip("this build supports automatic playback")
	}
	err := (playOptions{
		Output: "-",
		Speed:  1,
		Limit:  200,
	}).validate()
	if err == nil || !strings.Contains(err.Error(), "--output requires automatic FluidSynth playback") {
		t.Fatalf("validate returned %v; want an unsupported-platform error", err)
	}
}

func TestPlayStatusFollowsOutput(t *testing.T) {
	if got := (playOptions{}).statusWriter(); got != os.Stdout {
		t.Fatalf("status stream without --output = %v, want stdout", got)
	}
	for _, output := range []string{"song.wav", "-"} {
		if got := (playOptions{Output: output}).statusWriter(); got != os.Stderr {
			t.Fatalf("status stream with --output %q = %v, want stderr", output, got)
		}
	}
}
