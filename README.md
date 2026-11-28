# midi-kit

Inspect a Standard MIDI File, list its tracks, and play the whole file or a
selection of tracks. On Linux, `play` can start FluidSynth for you and play
through your default audio output. Use `--port` to send MIDI to another synth
or a hardware device instead.

## Build and inspect a file

From the repository root, run `make` (or `make build`). You need Make and
Go 1.24.2 or later, but no RPM, C compiler, or synthesizer. The build writes
`midi-kit` (`midi-kit.exe` for Windows) in the checkout without installing it.
If you don't have Make, run `go build .` instead.

```sh
make
./midi-kit --version
./midi-kit info testdata/demo.mid
./midi-kit tracks testdata/demo.mid
./midi-kit play --dry-run --tracks 1,3 --limit 12 testdata/demo.mid
```

The default build can inspect files and simulate playback. To send MIDI to a
synthesizer, [build with a MIDI backend](#build-from-source). The Make targets
all write to the same path, so switching backends replaces the previous binary.

The demo contains a tempo track and parts for piano, bass, and strings. Track
IDs start at 0, as shown by `tracks`; MIDI channels are displayed as 1–16.
Use `--tracks 1,3` or `--tracks 1-3` to limit playback, or omit the flag to play
all tracks. Tempo changes still apply when their track isn't selected. Put
playback flags before the filename.

`midi-kit help` and `midi-kit help <command>` print help to stdout;
`<command> --help` prints that command's help to stderr.
`midi-kit version` and `midi-kit --version` (or `-v`) print the same version.

## Versioning

To bump the version, edit [`VERSION`](VERSION) at the repository root. Keep it
to one line in `MAJOR.MINOR.PATCH` format. Every build embeds that value in the
executable, and the Fedora package uses it as the RPM version.

## Download for Windows

Download `midi-kit.exe` from the **Assets** section of a
[GitHub release](https://github.com/DuckBoss/midi-kit/releases). The Windows x64
build needs no installer, Go, or MIDI setup. It supports `info`, `tracks`, and
`play --dry-run`, but not live MIDI playback.

From the download folder in PowerShell:

```powershell
.\midi-kit.exe info "C:\path\to\song.mid"
.\midi-kit.exe tracks "C:\path\to\song.mid"
```

### Publish a Windows build

Publish a GitHub release with a tag of `v<version>` (or `<version>`) matching
the `VERSION` file on the tagged commit. The
[Windows executable workflow](.github/workflows/windows.yml) checks the tag
and smoke-tests `--version`, `info`, and `tracks` on Windows before attaching
`midi-kit.exe` to the release. If the tag does not match, no executable is
attached.

To build without publishing, choose **Actions → Windows executable → Run
workflow**, then download the `midi-kit-windows-amd64` artifact from the run.

## Play on Linux

With a playback-enabled build, run the commands below. If you built from
source, use `./midi-kit` instead of `midi-kit`.

```sh
midi-kit play testdata/demo.mid
midi-kit play --tracks 1,3 --soundfont "$HOME/Downloads/My SoundFont.sf2" testdata/demo.mid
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
midi-kit play --bank-select mma --soundfont "OSRS.sf2" "Track.mid"
```

Omitting `--bank-select` keeps FluidSynth's configured mode. The flag only
applies to the managed FluidSynth process, not an explicit `--port`.

### Install the Fedora RPM

From the project directory, install the build prerequisites and build the
local package:

```sh
sudo dnf install rpm-build golang gcc-c++ alsa-lib-devel
./packaging/fedora/build-rpm.sh
sudo dnf install ./dist/midi-kit-*.rpm
midi-kit --version
midi-kit play /path/to/your.mid
```

To try the demo, run `midi-kit play testdata/demo.mid` from the checkout; the
demo file is not installed by the RPM. The package declares dependencies on the
`fluidsynth` and `fluid-soundfont-gm` packages, so DNF installs both with the
RPM; neither is bundled. Nothing needs to run in a separate terminal. See the
[packaging notes](packaging/fedora/README.md) for build requirements and details.

### Build from source

`make build-midi` builds with the RtMidi backend. You need CGO and a C++
compiler, plus the ALSA development package on Linux (`libasound2-dev` on
Debian/Ubuntu or `alsa-lib-devel` on Fedora). On Linux, playback needs a working
ALSA sequencer. For automatic playback, also install FluidSynth and a General
MIDI SoundFont. On Fedora:

```sh
sudo dnf install gcc-c++ alsa-lib-devel fluidsynth fluid-soundfont-gm
make build-midi
./midi-kit play testdata/demo.mid
```

Without Make, run `CGO_ENABLED=1 go build -tags midi .` instead.

### Use an existing MIDI port

`--port` bypasses automatic FluidSynth startup. Start or connect your
synthesizer, then use its name or the ID printed by `ports`:

```sh
./midi-kit ports
./midi-kit play --port 'My MIDI Synth' testdata/demo.mid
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
make build-midicat
./midi-kit ports
```

Without Make, run `CGO_ENABLED=0 go build -tags midicat .` instead.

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
