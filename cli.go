package main

import (
	"fmt"
	"os"

	"github.com/urfave/cli/v2"

	"github.com/jason/midi-kit/internal/driver"
)

// exitCodeMetadataKey carries an exit status chosen by a callback that cannot
// return an error, such as an invalid help topic. App.Run has already finished
// by the time run reads it, so driver cleanup still runs.
const exitCodeMetadataKey = "midi-kit.exitCode"

// newApp builds the command-line application. Business logic lives in the
// cmd* functions; this file only wires command names, flags and help.
func newApp() *cli.App {
	return &cli.App{
		Name:  "midi-kit",
		Usage: "inspect and play Standard MIDI Files",
		UsageText: `midi-kit <command> [command options] <file.mid>

Run "midi-kit help <command>" for command help.`,
		Description:     "MIDI driver: " + driver.Name(),
		Version:         version,
		Writer:          os.Stdout,
		ErrWriter:       os.Stderr,
		CommandNotFound: helpTopicNotFound,
		// run interprets exit errors itself so the deferred MIDI driver
		// cleanup in run always executes.
		ExitErrHandler: func(*cli.Context, error) {},
		Before:         redirectLeafHelp,
		OnUsageError:   rootUsageError,
		Action:         rootAction,
		Commands: []*cli.Command{
			infoCommand(),
			tracksCommand(),
			playCommand(),
			portsCommand(),
			versionCommand(),
		},
	}
}

// redirectLeafHelp sends leaf-command help to stderr, matching the historical
// command help streams. The built-in help command (root help) stays on stdout.
// Actual command output uses fmt/os.Stdout directly and is unaffected.
func redirectLeafHelp(c *cli.Context) error {
	args := c.Args()
	if !args.Present() {
		return nil
	}
	command := c.Command.Command(args.First())
	if command == nil || command.HasName("help") {
		return nil
	}
	c.App.Writer = c.App.ErrWriter
	return nil
}

// helpTopicNotFound handles urfave's help fallback. A leaf "command --help
// argument" must still show that command's help with exit 0, matching the
// legacy flag parser, instead of treating the argument as a help topic. At the
// root, an unknown help topic is a usage error with a diagnostic.
func helpTopicNotFound(c *cli.Context, topic string) {
	if c.Command != nil && c.Command.Name != c.App.Name {
		_ = cli.ShowSubcommandHelp(c)
		return
	}
	fmt.Fprintf(c.App.ErrWriter, "No help topic for '%s'\n", topic)
	c.App.Metadata[exitCodeMetadataKey] = 1
}

// rootAction handles no command and unknown commands. Both print the root
// help on stdout and exit 2; unknown commands also explain themselves on
// stderr.
func rootAction(c *cli.Context) error {
	if c.Args().Present() {
		fmt.Fprintf(c.App.ErrWriter, "midi-kit: unknown command %q\n\n", c.Args().First())
	}
	_ = cli.ShowAppHelp(c)
	return cli.Exit("", 2)
}

// rootUsageError reports invalid root options like unknown commands: root help
// on stdout, a diagnostic on stderr, and exit 2.
func rootUsageError(c *cli.Context, err error, _ bool) error {
	fmt.Fprintf(c.App.ErrWriter, "midi-kit: unknown command: %v\n\n", err)
	_ = cli.ShowAppHelp(c)
	return cli.Exit("", 2)
}
