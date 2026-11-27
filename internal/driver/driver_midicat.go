//go:build midicat && !midi

package driver

import (
	_ "gitlab.com/gomidi/midi/v2/drivers/midicatdrv" // registers the midicat driver
)

const active = true

// Name returns the name of the compiled-in driver.
func Name() string { return "midicat" }

// Hint explains how to enable real MIDI ports.
func Hint() string {
	return `Using the midicat backend, which requires midicat 0.9.x on PATH.
See https://gitlab.com/gomidi/tools/-/releases.`
}
