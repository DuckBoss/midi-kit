//go:build !midi && !midicat

package driver

const active = false

// Name returns the name of the compiled-in driver.
func Name() string { return "none" }

// Hint explains how to enable real MIDI ports.
func Hint() string {
	return `No MIDI port driver is compiled in, so this build can inspect files and
simulate playback (--dry-run), but cannot send notes to a synthesizer.

Rebuild with RtMidi (requires CGO and a C++ compiler):

  CGO_ENABLED=1 go build -tags midi .

On Linux, also install the ALSA development library:
  Fedora:  sudo dnf install gcc-c++ alsa-lib-devel
  Debian:  sudo apt install g++ libasound2-dev

Alternatively, build with -tags midicat if midicat 0.9.x is on PATH.
See README.md for playback setup.`
}
