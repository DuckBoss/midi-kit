package main

import (
	"flag"
	"fmt"

	"gitlab.com/gomidi/midi/v2"

	"github.com/jason/midi-cli/internal/driver"
)

func cmdPorts(args []string) error {
	fs := flag.NewFlagSet("ports", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: midi-cli ports")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return fmt.Errorf("ports takes no arguments")
	}

	fmt.Printf("Driver: %s\n", driver.Name())
	if !driver.Active() {
		fmt.Println()
		fmt.Println(driver.Hint())
		return nil
	}

	ports := midi.GetOutPorts()
	if len(ports) == 0 {
		fmt.Println("\nNo MIDI output ports found.")
		fmt.Println("Connect a MIDI device or start a software synthesizer, then try again.")
		return nil
	}

	fmt.Printf("\nOutput ports (%d):\n", len(ports))
	for _, p := range ports {
		fmt.Printf("  %2d  %s\n", p.Number(), p.String())
	}
	return nil
}
