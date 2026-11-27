package midifile

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRead(t *testing.T) {
	// A one-track SMF whose only event is End of Track.
	const minimal = "MThd\x00\x00\x00\x06\x00\x00\x00\x01\x00\x60" +
		"MTrk\x00\x00\x00\x04\x00\xff\x2f\x00"

	for _, tt := range []struct {
		name     string
		format   uint16
		division uint16
		wantErr  string
	}{
		{"format 0", 0, 96, ""},
		{"format 1", 1, 480, ""},
		{"format 2", 2, 96, "independent sequences"},
		{"SMPTE 24", 0, 0xe828, "SMPTE time division"},
		{"zero division", 0, 0, "must be nonzero"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := []byte(minimal)
			binary.BigEndian.PutUint16(data[8:10], tt.format)
			binary.BigEndian.PutUint16(data[12:14], tt.division)
			path := filepath.Join(t.TempDir(), "test.mid")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}

			file, err := Read(path)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Read: got error %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if file.Format() != tt.format || len(file.Tracks) != 1 {
				t.Errorf("Read: got format %d, %d tracks", file.Format(), len(file.Tracks))
			}
		})
	}
}
