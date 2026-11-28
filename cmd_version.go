package main

import (
	"errors"
	"os"

	"github.com/urfave/cli/v2"
)

// Source builds use this default. The Fedora build sets it from the spec.
var version = "0.1.0"

func versionCommand() *cli.Command {
	return &cli.Command{
		Name:      "version",
		Usage:     "print the version",
		UsageText: "midi-kit version",
		Action: func(c *cli.Context) error {
			if c.NArg() != 0 {
				_ = cli.ShowSubcommandHelp(c)
				return errors.New("version takes no arguments")
			}
			// Leaf help goes to stderr, but version output goes to stdout.
			c.App.Writer = os.Stdout
			cli.ShowVersion(c)
			return nil
		},
	}
}
