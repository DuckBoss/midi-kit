//go:build !linux

package main

// stdoutIsTerminal is not needed where automatic FluidSynth playback is
// unavailable: play rejects --output there before it reaches this check.
func stdoutIsTerminal() bool { return false }
