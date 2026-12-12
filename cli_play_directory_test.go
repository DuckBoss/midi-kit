package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
