package main

import (
	"fmt"

	"github.com/urfave/cli/v2"
	"gitlab.com/gomidi/midi/v2"

	"github.com/jason/midi-cli/internal/driver"
)

func portsCommand() *cli.Command {
	return &cli.Command{
		Name:      "ports",
		Usage:     "list MIDI output ports",
		UsageText: "midi-cli ports",
		Action: func(c *cli.Context) error {
			if c.NArg() != 0 {
				_ = cli.ShowSubcommandHelp(c)
				return fmt.Errorf("ports takes no arguments")
			}
			return cmdPorts()
		},
	}
}

func cmdPorts() error {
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
