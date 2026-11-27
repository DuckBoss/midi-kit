package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPlayDryRunDoesNotRequireSynth(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	err := cmdPlay([]string{
		"--dry-run", "--tracks", "1,3", "--limit", "1",
		"--soundfont", filepath.Join(dir, "missing.sf2"), "--bank-select", "mma", "testdata/demo.mid",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPlayRejectsSoundFontWithExplicitPort(t *testing.T) {
	err := cmdPlay([]string{"--port", "0", "--soundfont", "test.sf2", "testdata/demo.mid"})
	if err == nil || !strings.Contains(err.Error(), "--soundfont cannot be used with --port") {
		t.Fatalf("cmdPlay returned %v; want a flag conflict", err)
	}
}

func TestPlayRejectsBankSelectWithExplicitPort(t *testing.T) {
	err := cmdPlay([]string{"--port", "0", "--bank-select", "mma", "testdata/demo.mid"})
	if err == nil || !strings.Contains(err.Error(), "--bank-select cannot be used with --port") {
		t.Fatalf("cmdPlay returned %v; want a flag conflict", err)
	}
}

func TestPlayRejectsInvalidBankSelect(t *testing.T) {
	err := cmdPlay([]string{"--dry-run", "--bank-select", "not-a-mode", "testdata/demo.mid"})
	if err == nil || !strings.Contains(err.Error(), "--bank-select: invalid mode") {
		t.Fatalf("cmdPlay returned %v; want invalid bank mode error", err)
	}
}
