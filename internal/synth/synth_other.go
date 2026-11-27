//go:build !linux

package synth

import (
	"context"
	"errors"
	"os"
)

// Supported reports whether automatic FluidSynth playback is available in
// this build. FluidSynth is only auto-started on Linux.
func Supported() bool { return false }

// Start is unavailable outside Linux.
func Start(context.Context, Options) (*Session, error) {
	return nil, errors.New("automatic FluidSynth playback is only supported on Linux")
}

func terminateProcess(p *os.Process) {
	if p != nil {
		_ = p.Kill()
	}
}
