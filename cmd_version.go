package main

import (
	_ "embed"
	"errors"
	"os"
	"strings"

	"github.com/urfave/cli/v2"
)

//go:embed VERSION
var embeddedVersion string

var version = strings.TrimSpace(embeddedVersion)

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
