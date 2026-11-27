// Package synth launches and manages a private FluidSynth process for
// playback. It is used when the user does not name an existing MIDI port.
//
// The implementation is Linux-only because it relies on FluidSynth's ALSA
// sequencer backend; Supported reports whether the current build can use it.
package synth

import (
	"fmt"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"gitlab.com/gomidi/midi/v2/drivers"
)

const defaultCloseTimeout = 2 * time.Second

// Options configures a private FluidSynth session.
type Options struct {
	SoundFont  string // Empty uses a system General MIDI SoundFont.
	BankSelect string // Empty leaves FluidSynth's configured bank mode unchanged.
}

// Validate checks the bank mode before it is written to the private config.
func (opts Options) Validate() error {
	switch opts.BankSelect {
	case "", "gm", "gm2", "gs", "xg", "mma":
		return nil
	default:
		return fmt.Errorf("invalid mode %q; use gm, gm2, gs, xg, or mma", opts.BankSelect)
	}
}

// Session is a running private FluidSynth process and the MIDI port it
// exposes.
type Session struct {
	// Port is the ALSA sequencer output port created by this session's
	// FluidSynth. It is closed; the caller must Open it before sending and
	// Close it before calling Close.
	Port drivers.Out

	name    string
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	done    chan struct{}
	closeAt time.Duration

	// waitErr and unexpected are written before done is closed and are read
	// only after Done fires.
	waitErr    error
	unexpected bool

	closing   atomic.Bool
	closeOnce sync.Once
}

// Done is closed once the FluidSynth process has exited and been reaped.
func (s *Session) Done() <-chan struct{} { return s.done }

// ExitError reports an unexpected FluidSynth exit. It returns nil while the
// process is still running and after an intentional Close, and a non-nil
// error after an unexpected exit, including a zero exit status.
func (s *Session) ExitError() error {
	select {
	case <-s.done:
	default:
		return nil
	}
	if !s.unexpected {
		return nil
	}
	if s.waitErr == nil {
		return fmt.Errorf("FluidSynth (%s) exited unexpectedly with status 0", s.name)
	}
	return fmt.Errorf("FluidSynth (%s) exited unexpectedly: %w", s.name, s.waitErr)
}

// Close stops the private FluidSynth process. It asks the child's command
// shell to quit, closes its stdin, waits up to two seconds and then kills the
// process group and waits for it to be reaped. Close is idempotent.
func (s *Session) Close() {
	s.closeOnce.Do(func() {
		s.closing.Store(true)
		if s.stdin != nil {
			// FluidSynth panics if its shell sees stdin EOF without a
			// command, so request a clean quit before closing the pipe.
			_, _ = io.WriteString(s.stdin, "quit\n")
			_ = s.stdin.Close()
		}

		timeout := s.closeAt
		if timeout <= 0 {
			timeout = defaultCloseTimeout
		}
		select {
		case <-s.done:
			return
		case <-time.After(timeout):
		}

		if s.cmd != nil {
			terminateProcess(s.cmd.Process)
		}
		// cmd.Wait runs in the watcher goroutine; kill makes it return.
		select {
		case <-s.done:
		case <-time.After(defaultCloseTimeout):
		}
	})
}

// start launches the child and begins waiting for it. It must be called
// exactly once, after the command's stdin pipe has been attached.
func (s *Session) start() error {
	if err := s.cmd.Start(); err != nil {
		return err
	}
	go func() {
		err := s.cmd.Wait()
		s.waitErr = err
		s.unexpected = !s.closing.Load()
		close(s.done)
	}()
	return nil
}
