//go:build midi

package driver

import (
	_ "gitlab.com/gomidi/midi/v2/drivers/rtmididrv" // registers the rtmidi driver
)

const active = true

// Name returns the name of the compiled-in driver.
func Name() string { return "rtmidi" }

// Hint explains how to enable real MIDI ports.
func Hint() string {
	return `Using the rtmidi backend. Make sure a MIDI synthesizer is running and
connected (for example fluidsynth with an ALSA sequencer port), then run
"midi-kit ports" to list it.`
}
