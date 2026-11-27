// Package driver reports which MIDI port backend (if any) is compiled in.
//
// Ports are provided by gomidi drivers, which register themselves via blank
// import. Keeping the imports behind build tags means the default build has no
// CGO dependency and can still parse, inspect and schedule MIDI files.
package driver

// Active reports whether a MIDI port driver is compiled into this binary.
func Active() bool { return active }
