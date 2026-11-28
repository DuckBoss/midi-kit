package main

import (
	"path/filepath"
	"strings"
	"testing"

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
