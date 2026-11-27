// Command midi-cli inspects and plays Standard MIDI Files.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/urfave/cli/v2"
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
	app := newApp()
	err := app.Run(append([]string{"midi-cli"}, args...))
	if code, ok := app.Metadata[exitCodeMetadataKey].(int); ok {
		return code
	}
	if err == nil {
		return 0
	}
	var exitErr cli.ExitCoder
	if errors.As(err, &exitErr) {
		if exitErr.Error() != "" {
			fmt.Fprintln(os.Stderr, exitErr)
		}
		return exitErr.ExitCode()
	}
	fmt.Fprintf(os.Stderr, "midi-cli: %v\n", err)
	return 1
}
