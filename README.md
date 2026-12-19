# midi-kit

Inspect a Standard MIDI File, list its tracks, and play the whole file or a
selection of tracks. On Linux, `play` can start FluidSynth for you and play
through your default audio output. Use `--port` to send MIDI to another synth
or a hardware device instead.

Jump to [Linux playback](#play-on-linux),
[Windows download](#download-for-windows), or
[build for inspection](#build-and-inspect-a-file).

## Play on Linux

Install a release package or [build from source](#build-from-source), then
[play a file](#play-a-file) or [play a directory](#play-a-directory).

### Install a release package

Download the x86-64 package for your distribution from the **Assets** section
of a [GitHub release](https://github.com/DuckBoss/midi-kit/releases). Run the
commands below from the download directory.

DNF and APT resolve `fluidsynth`, `fluid-soundfont-gm` (the General MIDI
SoundFont), and required shared libraries from your distribution's
repositories. None of these dependencies are bundled.

#### Install the Fedora RPM

On Fedora 44/45/+ (`x86_64`):

```sh
sudo dnf install ./midi-kit-*.rpm
```

See the [Fedora packaging notes](packaging/fedora/README.md) to build an RPM
locally.

#### Install the Ubuntu DEB

On Ubuntu 24.04 LTS (`amd64`):

```sh
sudo apt update
sudo apt install ./midi-kit_*.deb
```

If APT can't find a dependency such as `fluidsynth`, enable Ubuntu's Universe
repository with `sudo add-apt-repository universe`, run `sudo apt update`
again, and retry the install.

### Build from source

`make build-midi` builds with the RtMidi backend. You need Go 1.24.2 or later
on `PATH` ([official install instructions](https://go.dev/doc/install)), CGO,
a C++ compiler, `make`, and the ALSA development package. Run the commands for
your distribution from the checkout root. They also install FluidSynth and the
General MIDI SoundFont used for automatic playback.

#### Ubuntu and Debian

```sh
sudo apt update
sudo apt install build-essential libasound2-dev fluidsynth fluid-soundfont-gm
make build-midi
./midi-kit play testdata/demo.mid
```

`build-essential` includes `make` and the C/C++ compiler; `libasound2-dev` is
for the RtMidi backend. FluidSynth is installed as a program; no FluidSynth
development headers are needed.

> **Troubleshooting:** On Ubuntu, if APT can't find `fluidsynth`, see the
> Universe instructions under [Install the Ubuntu DEB](#install-the-ubuntu-deb).

#### Fedora

```sh
sudo dnf install make gcc-c++ alsa-lib-devel fluidsynth fluid-soundfont-gm
make build-midi
./midi-kit play testdata/demo.mid
```

On either distribution, without Make, run `CGO_ENABLED=1 go build -tags midi .`
instead.

### Play a file

Automatic playback needs a working ALSA sequencer and a desktop session with
PulseAudio or PipeWire-Pulse. Run `play` as your logged-in desktop user,
without `sudo` or `--port`. Use `./midi-kit` instead of `midi-kit` for a source
build.

```sh
midi-kit play /path/to/song.mid
```

The packages do not install the demo file. To try it, run these examples from
the checkout:

```sh
midi-kit play testdata/demo.mid
midi-kit play --tracks 1,3 --soundfont "$HOME/Downloads/My SoundFont.sf2" testdata/demo.mid
```

Without `--port`, `play` starts its own FluidSynth process, connects to it over
ALSA MIDI, and stops it when playback ends or you press Ctrl-C. Audio goes to
your default output. It uses the system General MIDI SoundFont unless you pass
`--soundfont PATH`. Listing ports and dry runs do not start FluidSynth.

If `/dev/snd/seq` is missing on native Ubuntu, try `sudo modprobe snd_seq`.

For MIDI files that address SoundFont banks with both bank-select controllers, 
pass `--bank-select mma` with their SoundFont:

```sh
midi-kit play --bank-select mma --soundfont "soundfont.sf2" "track.mid"
```

Omitting `--bank-select` keeps FluidSynth's configured mode. The flag only
applies to the managed FluidSynth process, not an explicit `--port`.

### Render audio to a file

Pass `--output PATH` to write the audio instead of playing it, with the same
track selection, speed, SoundFont and bank-select mode as playback. FluidSynth
picks the format from the file name extension (`.wav`, `.flac` and others) and
overwrites an existing file.

A single MIDI file is written as fast as your computer can render it, not in
real time:

```sh
midi-kit play --tracks 3 --soundfont "soundfont.sf2" --output "track.wav" "song.mid"
```

`--output -` writes a WAV stream to standard output, so another tool can
convert or compress it:

```sh
midi-kit play --tracks 3 --output - "song.mid" | ffmpeg -i - "track.mp3"
```

The stream, and `--output PATH` for a directory of MIDI files, are rendered in
real time, so they take as long as the audio they produce.

With `--output`, status messages go to standard error, so the stream stays
clean. `--output` cannot be combined with `--port` or `--dry-run`.

### Play a directory

```sh
midi-kit play --dry-run --limit 1 "/path/to/MIDI collection"
midi-kit play "/path/to/MIDI collection"
```

Each top-level regular file ending in `.mid` or `.midi` is one playlist entry,
regardless of extension case or how many tracks it contains. Subdirectories
are not scanned. Files play one at a time in case-sensitive filename order
(for example, `B.mid` before `a.mid`). An empty playlist reports an error.

The dry run previews each file in the same order without opening a MIDI port
or starting FluidSynth. `--tracks` selects tracks within each file, not
positions in the playlist; `--limit` caps the preview for each file. Press
Ctrl-C to stop the entire playlist. A file error also stops playback without
starting any later entries.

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

Maintainers can publish a build with
[Publish a Windows build](CONTRIBUTING.md#publish-a-windows-build).

## Build and inspect a file

If you only need inspection and dry runs, build the default binary. From the
repository root, run `make` (or `make build`). You need Make and Go 1.24.2 or
later, but no RPM, C compiler, synthesizer, or MIDI setup. The build writes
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
synthesizer, [install a Linux release package](#install-a-release-package) or
[build with a MIDI backend](#build-from-source). The Make targets all write to
the same path, so switching backends replaces the previous binary.

The demo contains a tempo track and parts for piano, bass, and strings. Track
IDs start at 0, as shown by `tracks`; MIDI channels are displayed as 1–16. Use
`--tracks 1,3` or `--tracks 1-3` to limit playback, or omit the flag to play
all tracks. Tempo changes still apply when their track isn't selected. Put
playback flags before the file or directory path.

`midi-kit help` and `midi-kit help <command>` print help to stdout;
`<command> --help` prints that command's help to stderr.
`midi-kit version` and `midi-kit --version` (or `-v`) print the same version.

## Supported files

- Supports Standard MIDI File formats 0 and 1 with ticks-per-quarter-note
  timing. Format 0 keeps all channels in one track; `--tracks` can't separate
  instruments in that format.
- Format 2 (independent sequences) and SMPTE timing are not currently supported.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for versioning, tests, and instructions
for publishing Linux packages and Windows builds.
