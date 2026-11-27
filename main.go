// Command midi-cli inspects and plays Standard MIDI Files.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"gitlab.com/gomidi/midi/v2"

	"github.com/jason/midi-cli/internal/driver"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if driver.Active() {
		defer midi.CloseDriver()
	}
	if len(args) == 0 {
		usage()
		return 2
	}

	var err error
	switch args[0] {
	case "info":
		err = cmdInfo(args[1:])
	case "tracks":
		err = cmdTracks(args[1:])
	case "play":
		err = cmdPlay(args[1:])
	case "ports":
		err = cmdPorts(args[1:])
	case "help", "-h", "--help":
		usage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "midi-cli: unknown command %q\n\n", args[0])
		usage()
		return 2
	}

	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "midi-cli: %v\n", err)
		return 1
	}
	return 0
}

func usage() {
	fmt.Printf(`midi-cli — inspect and play Standard MIDI Files

Usage:
  midi-cli info   <file.mid>          file header, tempo and duration
  midi-cli tracks <file.mid>          per-track table
  midi-cli play   [flags] <file.mid>  play via FluidSynth (Linux) or a MIDI port
  midi-cli ports                      list MIDI output ports
  midi-cli help

Run "midi-cli <command> -h" for command flags.
MIDI driver: %s
`, driver.Name())
}
