# Fedora RPM for midi-kit

This recipe builds the standalone RPM locally and for GitHub releases, where
the target is Fedora 44 x86-64. Fedora does not distribute this package. The
project has no declared license; the spec uses `LicenseRef-Unspecified` to
record that, not to grant a license. The third-party notices do not license
midi-kit itself.

For a prebuilt package, see
[Install the Fedora RPM](../../README.md#install-the-fedora-rpm).
To build the CLI without packaging or installing an RPM, see
[the source build instructions](../../README.md#build-and-inspect-a-file).

## Prerequisites

- Fedora with `rpm-build`, `golang >= 1.24.2`, `gcc-c++`, and `alsa-lib-devel`
- Network access on the first build if the Go module dependencies are not
  already in the module cache

The build script checks the prerequisites but never installs system packages.
To install the build packages on Fedora:

```sh
sudo dnf install rpm-build golang gcc-c++ alsa-lib-devel
```

## Build

From the project root:

```sh
packaging/fedora/build-rpm.sh
```

From this directory:

```sh
./build-rpm.sh
```

The script writes the RPM to `<project>/dist` by default. To choose another
output directory, pass it as the only argument; from this directory, for
example, `./build-rpm.sh /tmp/midi-rpms`. The script reports the RPM path on
success. It builds in a fresh scratch directory under `/tmp/opencode` (override
the parent with `MIDI_KIT_RPM_SCRATCH`) and copies only the resulting RPM to the
output directory.

The staged source archive contains the top-level Go sources, `internal/**/*.go`,
`go.mod`, `go.sum`, `README.md`, `VERSION`, and the notices from
`packaging/THIRD-PARTY-NOTICES`. It does not contain `.git`, `testdata` (including
user-provided MIDI files), any pre-existing binary, or `vendor/`. The build
does not modify the original sources or `go.mod`/`go.sum`.

The build script reads the repository's [`VERSION`](../../VERSION) and uses it
for both the RPM metadata and the version reported by `midi-kit --version`.

The binary is built with `CGO_ENABLED=1` and `-tags midi`, so it uses the RtMidi
backend and needs the C++ compiler and ALSA development files at build time.

## What the package contains and requires

- Installs `/usr/bin/midi-kit`.
- Installs `README.md` under `/usr/share/doc/midi-kit/`.
- Installs `THIRD-PARTY-NOTICES` under `/usr/share/licenses/midi-kit/`.
- Declares hard runtime requirements on `fluidsynth` and
  `fluid-soundfont-gm` (the General MIDI SoundFont). DNF resolves these and
  required shared libraries from the configured repositories.
- Does not bundle FluidSynth, a SoundFont, `testdata/demo.mid`, Go module
  sources, or any other upstream binary/sample. It is not a self-contained or
  offline package.
- Does not install a service or start anything at package-install time.

## Verify the result

```sh
rpm -qpR /path/to/midi-kit-*.rpm
rpm -qpl /path/to/midi-kit-*.rpm
```

`rpm -qpR` should show `fluidsynth` and `fluid-soundfont-gm` (plus generated
shared-library requirements), and `rpm -qpl` should show `/usr/bin/midi-kit`
and the notices file.

To install a local build, run `sudo dnf install ./dist/midi-kit-*.rpm` from the
checkout root (adjust the path if you chose another output directory). Check
the version with `midi-kit --version`, then
[play a file](../../README.md#play-a-file).
