# midi-cli

Inspect a Standard MIDI File, list its tracks, and play the whole file or a
selection of tracks. On Linux, `play` can start FluidSynth for you and play
through your default audio output. Use `--port` to send MIDI to another synth
or a hardware device instead.

## Inspect a file without MIDI hardware

Requires Go 1.24.2 or later. The default build doesn't need CGO or a synthesizer.
From the project directory:

```sh
go build -o midi-cli .
./midi-cli --version
./midi-cli info testdata/demo.mid
./midi-cli tracks testdata/demo.mid
./midi-cli play --dry-run --tracks 1,3 --limit 12 testdata/demo.mid
```

The demo contains a tempo track and parts for piano, bass, and strings. Track
IDs start at 0, as shown by `tracks`; MIDI channels are displayed as 1–16.
Use `--tracks 1,3` or `--tracks 1-3` to limit playback, or omit the flag to play
all tracks. Tempo changes still apply when their track isn't selected. Put
playback flags before the filename.

`midi-cli help` and `midi-cli help <command>` print help to stdout;
`<command> --help` prints that command's help to stderr.
`midi-cli version` and `midi-cli --version` (or `-v`) print the same version.

## Play on Linux

With a playback-enabled build, run:

```sh
midi-cli play testdata/demo.mid
midi-cli play --tracks 1,3 --soundfont "$HOME/Downloads/My SoundFont.sf2" testdata/demo.mid
```

Without `--port`, `play` starts its own FluidSynth process, connects to it over
ALSA MIDI, and stops it when playback ends or you press Ctrl-C. Audio goes to
your default PulseAudio or PipeWire-Pulse output. It uses the system General
MIDI SoundFont unless you pass `--soundfont PATH`. Listing ports and dry runs
do not start FluidSynth.

For MIDI files that address SoundFont banks with both bank-select controllers
(such as Old School RuneScape exports), pass `--bank-select mma` with their
SoundFont:

```sh
midi-cli play --bank-select mma --soundfont "OSRS.sf2" "Track.mid"
```

Omitting `--bank-select` keeps FluidSynth's configured mode. The flag only
applies to the managed FluidSynth process, not an explicit `--port`.

### Install the Fedora RPM

From the project directory, install the build prerequisites and build the
local package:

```sh
sudo dnf install rpm-build golang gcc-c++ alsa-lib-devel
./packaging/fedora/build-rpm.sh
sudo dnf install ./dist/midi-cli-*.rpm
midi-cli --version
midi-cli play /path/to/your.mid
```

To try the demo, run `midi-cli play testdata/demo.mid` from the checkout; the
demo file is not installed by the RPM. The package declares dependencies on the
`fluidsynth` and `fluid-soundfont-gm` packages, so DNF installs both with the
RPM; neither is bundled. Nothing needs to run in a separate terminal. See the
[packaging notes](packaging/fedora/README.md) for build requirements and details.

### Build from source

Build with the RtMidi backend. You need CGO and a C++ compiler, and on Linux the
ALSA development package (`libasound2-dev` on Debian/Ubuntu or `alsa-lib-devel`
on Fedora) plus a working ALSA sequencer. For automatic playback, also install
FluidSynth and a General MIDI SoundFont. On Fedora:

```sh
sudo dnf install gcc-c++ alsa-lib-devel fluidsynth fluid-soundfont-gm
CGO_ENABLED=1 go build -tags midi -o midi-cli .
./midi-cli play testdata/demo.mid
```

### Use an existing MIDI port

`--port` bypasses automatic FluidSynth startup. Start or connect your
synthesizer, then use its name or the ID printed by `ports`:

```sh
./midi-cli ports
./midi-cli play --port 'My MIDI Synth' testdata/demo.mid
```

The ALSA `Midi Through` port does not make sound on its own. Outside Linux,
automatic FluidSynth startup is not supported; omit `--port` to use the
only available port, or specify one if there are several. `--speed 2`
doubles live playback speed.

### Optional: use midicat instead of compiling RtMidi

The `midicat` build doesn't require CGO, but it needs the `midicat` **0.9.x**
executable on `PATH` at runtime. Gomidi provides
[releases for Linux and Windows](https://gitlab.com/gomidi/tools/-/releases);
on macOS, build the helper from source. Check the version first:

```sh
midicat version -s
CGO_ENABLED=0 go build -tags midicat -o midi-cli .
./midi-cli ports
```

This build won't start without a compatible helper, even for `--help` or
`--dry-run`. Use the default build for inspection without any MIDI setup.

## Supported files and development

- Supports Standard MIDI File formats 0 and 1 with ticks-per-quarter-note
  timing. Format 0 keeps all channels in one track; `--tracks` can't separate
  instruments in that format.
- Format 2 (independent sequences) and SMPTE timing are not currently supported.

```sh
go test ./...
CGO_ENABLED=1 go test -tags midi ./...
go run ./testdata/generate  # regenerate testdata/demo.mid
```

The tagged run uses the RtMidi backend and needs the build prerequisites
described above. The no-driver `ports` test is skipped when a MIDI driver is
compiled in.
