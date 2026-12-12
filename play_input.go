package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// playSource is the resolved play input: either one file or the sorted
// top-level MIDI files of a directory.
type playSource struct {
	Path  string
	IsDir bool
	Files []string
}

// resolvePlaySource classifies path with os.Stat. A directory expands to its
// regular, top-level .mid and .midi files (case-insensitive extension) in
// filename order, which os.ReadDir guarantees. It never recurses into
// subdirectories or reads file contents.
func resolvePlaySource(path string) (playSource, error) {
	info, err := os.Stat(path)
	if err != nil {
		return playSource{}, fmt.Errorf("reading %s: %w", path, err)
	}

	src := playSource{Path: path, IsDir: info.IsDir()}
	if !src.IsDir {
		return src, nil
	}

	entries, err := os.ReadDir(path)
	if err != nil {
		return playSource{}, fmt.Errorf("reading directory %s: %w", path, err)
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !isMIDIFile(entry.Name()) {
			continue
		}
		src.Files = append(src.Files, filepath.Join(path, entry.Name()))
	}
	if len(src.Files) == 0 {
		return playSource{}, fmt.Errorf("no MIDI files (.mid or .midi) found in directory %s", path)
	}
	return src, nil
}

// isMIDIFile reports whether name ends in .mid or .midi, ignoring case.
func isMIDIFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mid", ".midi":
		return true
	default:
		return false
	}
}

// printPlaylist writes one discovered file path per line.
func printPlaylist(files []string) {
	for _, file := range files {
		fmt.Println(file)
	}
}
