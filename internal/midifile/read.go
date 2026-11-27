// Package midifile reads Standard MIDI Files supported by the CLI.
package midifile

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"os"

	"gitlab.com/gomidi/midi/v2/smf"
)

// Read loads a format 0 or 1 file with ticks-per-quarter-note timing.
func Read(path string) (*smf.SMF, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := bufio.NewReader(f)
	hdr, err := r.Peek(14)
	if err != nil {
		return nil, fmt.Errorf("%s: reading MIDI header: %w", path, err)
	}
	if string(hdr[:4]) != "MThd" || binary.BigEndian.Uint32(hdr[4:8]) < 6 {
		return nil, fmt.Errorf("%s: invalid Standard MIDI File header", path)
	}
	if binary.BigEndian.Uint16(hdr[8:10]) == 2 {
		return nil, fmt.Errorf("%s: MIDI format 2 contains independent sequences and is not supported", path)
	}
	// gomidi's reader assumes metric ticks when it finalizes its tempo map.
	// Reject SMPTE here, before the reader reaches that type assertion.
	division := binary.BigEndian.Uint16(hdr[12:14])
	if division&0x8000 != 0 {
		return nil, fmt.Errorf("%s: SMPTE time division is not supported; expected ticks per quarter note", path)
	}
	if division == 0 {
		return nil, fmt.Errorf("%s: ticks per quarter note must be nonzero", path)
	}

	s, err := smf.ReadFrom(r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}
