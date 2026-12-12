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

// playlistLines splits a directory dry-run listing into one path per line.
func playlistLines(t *testing.T, result cliResult) []string {
	t.Helper()
	if result.stdout == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(result.stdout, "\n"), "\n")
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

	// Deliberately create entries out of filename order. Beta.Midi is a real
	// multi-track MIDI file, which must still contribute exactly one entry.
	writePlaylistFile(t, filepath.Join(dir, "zeta.MID"))
	writePlaylistFile(t, filepath.Join(dir, "gamma.mIdI"))
	writePlaylistFile(t, filepath.Join(dir, "alpha.mid"))
	writeDemoCopy(t, filepath.Join(dir, "Beta.Midi"))
	writePlaylistFile(t, filepath.Join(dir, "delta.MIDI"))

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

	want := []string{
		filepath.Join(dir, "Beta.Midi"),
		filepath.Join(dir, "alpha.mid"),
		filepath.Join(dir, "delta.MIDI"),
		filepath.Join(dir, "gamma.mIdI"),
		filepath.Join(dir, "zeta.MID"),
	}

	first := runCLI(t, "play", "--dry-run", dir)
	requireExit(t, first, 0)
	requireStderrEmpty(t, first)
	if got := playlistLines(t, first); !slices.Equal(got, want) {
		t.Fatalf("playlist = %#v, want %#v\n%s", got, want, first.dump())
	}
	for _, unwanted := range []string{"Selected tracks:", "Playable events:", "TIME\tTRK\tMESSAGE"} {
		requireStdoutNotContains(t, first, unwanted)
	}

	second := runCLI(t, "play", "--dry-run", dir)
	requireExit(t, second, 0)
	requireStderrEmpty(t, second)
	if second.stdout != first.stdout {
		t.Fatalf("playlist order changed between runs:\nfirst:\n%s\nsecond:\n%s", first.stdout, second.stdout)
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

	t.Run("directory playback requires dry run", func(t *testing.T) {
		dir := t.TempDir()
		writePlaylistFile(t, filepath.Join(dir, "song.mid"))

		result := runCLI(t, "play", dir)
		requireExit(t, result, 1)
		requireStdoutEmpty(t, result)
		requireStderrContains(t, result, dir)
		requireStderrContainsFold(t, result, "not yet supported")
		requireStderrContains(t, result, "--dry-run")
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
