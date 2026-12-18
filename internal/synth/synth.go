// Package synth launches and manages a private FluidSynth process for
// playback. It is used when the user does not name an existing MIDI port.
//
// The implementation is Linux-only because it relies on FluidSynth's ALSA
// sequencer backend; Supported reports whether the current build can use it.
package synth

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"gitlab.com/gomidi/midi/v2/drivers"
)

// Audio written for Options.Output is always 16-bit stereo at this sample
// rate. The private FluidSynth config pins the synthesizer to these values,
// and the header of the stdout stream describes the same format.
const (
	outputSampleRate = 44100
	outputFormat     = "s16"
	outputChannels   = 1 // Each FluidSynth audio channel is a stereo pair.
)

const defaultCloseTimeout = 2 * time.Second

// Options configures a private FluidSynth session.
type Options struct {
	SoundFont  string // Empty uses a system General MIDI SoundFont.
	BankSelect string // Empty leaves FluidSynth's configured bank mode unchanged.
	// Output is an audio file for FluidSynth to write instead of playing
	// through the audio server. The file extension picks the format, for
	// example ".wav" or ".flac"; an existing file is replaced. The special
	// value "-" writes a WAV stream to standard output: a header first, then
	// the raw PCM FluidSynth produces. Empty plays through the audio server.
	Output string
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
	stopMu    sync.Mutex

	// stream is set for Options.Output "-".
	stream *audioStream
}

// audioStream relays the raw PCM FluidSynth writes to a private pipe on to
// the process's stdout, behind the WAV header already written there.
// FluidSynth must not open stdout itself: it truncates the file it opens,
// which would blank the header and anything that was in a redirected file
// before (task 0001, evidence 34 and 35).
type audioStream struct {
	out  io.Writer
	read *os.File
	done chan struct{} // closed once the copy has finished

	mu  sync.Mutex
	err error
}

// relay copies until FluidSynth closes its end of the pipe, then reports the
// outcome. When stdout can no longer be written, nothing can use the audio,
// so the synthesizer is stopped right away.
func (a *audioStream) relay(s *Session) {
	_, err := io.Copy(a.out, a.read)
	_ = a.read.Close()
	a.mu.Lock()
	a.err = err
	a.mu.Unlock()
	// Signal first: the shutdown below and any Close wait for this.
	close(a.done)
	if err != nil {
		s.shutdown(true)
	}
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
	if s.stream != nil {
		s.stream.mu.Lock()
		err := s.stream.err
		s.stream.mu.Unlock()
		if err != nil {
			return fmt.Errorf("writing the audio stream to stdout: %w; the program reading it may have exited early", err)
		}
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
// process group and waits for it to be reaped. When the audio stream is
// relayed to stdout, Close returns only after every byte the child wrote has
// been written there. Close is idempotent.
func (s *Session) Close() {
	s.closeOnce.Do(func() { s.shutdown(false) })
}

// shutdown stops the child. With kill set it is terminated at once: the
// reader of the audio stream is gone, so a clean quit could never complete.
func (s *Session) shutdown(kill bool) {
	s.stopMu.Lock()
	defer s.stopMu.Unlock()
	s.closing.Store(true)

	if !kill {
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
			s.flushStream()
			return
		case <-time.After(timeout):
		}
	}

	if s.cmd != nil {
		terminateProcess(s.cmd.Process)
	}
	// cmd.Wait runs in the watcher goroutine; kill makes it return.
	select {
	case <-s.done:
	case <-time.After(defaultCloseTimeout):
	}
	s.flushStream()
}

// flushStream waits for the audio relay to finish. It returns at once when
// the relay itself asked for the shutdown, or after an earlier flush.
func (s *Session) flushStream() {
	if s.stream != nil {
		<-s.stream.done
	}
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

// wavHeader returns the 44-byte header of the WAV stream written to standard
// output for Options.Output "-". Both sizes hold the largest possible value
// because the length of the stream is unknown while it is written; readers
// such as ffmpeg treat that as an unknown length.
func wavHeader() []byte {
	var h [44]byte
	copy(h[0:4], "RIFF")
	binary.LittleEndian.PutUint32(h[4:8], math.MaxUint32)
	copy(h[8:12], "WAVE")
	copy(h[12:16], "fmt ")
	binary.LittleEndian.PutUint32(h[16:20], 16)                 // size of this chunk
	binary.LittleEndian.PutUint16(h[20:22], 1)                  // PCM
	binary.LittleEndian.PutUint16(h[22:24], 2)                  // stereo
	binary.LittleEndian.PutUint32(h[24:28], outputSampleRate)   // samples per second
	binary.LittleEndian.PutUint32(h[28:32], outputSampleRate*4) // bytes per second
	binary.LittleEndian.PutUint16(h[32:34], 4)                  // bytes per sample frame
	binary.LittleEndian.PutUint16(h[34:36], 16)                 // bits per sample
	copy(h[36:40], "data")
	binary.LittleEndian.PutUint32(h[40:44], math.MaxUint32)
	return h[:]
}
