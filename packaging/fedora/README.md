# Local Fedora RPM for midi-kit

This directory builds a **local** installable RPM from this checkout. It is
not a Fedora package, has not been reviewed for distribution, and declares no
upstream license. The spec uses `LicenseRef-Unspecified` only to record that
the project has no declared license; it does not grant one.

To build the CLI without packaging or installing an RPM, see
[the source build instructions](../../README.md#build-and-inspect-a-file).

## Prerequisites

- Fedora with `rpm-build`, `golang >= 1.24.2`, `gcc-c++`, and `alsa-lib-devel`
- Network access on the first build if the Go module dependencies are not
  already in the module cache

The build script checks these tools but never installs system packages.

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
`go.mod`, `go.sum`, `README.md`, and `VERSION` only. It does not contain `.git`,
`testdata` (including user-provided MIDI files), any pre-existing binary, or
`vendor/`. The project tree is not modified, and `go.mod`/`go.sum` are not
rewritten.

The build script reads the repository's [`VERSION`](../../VERSION) and uses it
for both the RPM metadata and the version reported by `midi-kit --version`.

The binary is built with `CGO_ENABLED=1` and `-tags midi`, so it uses the RtMidi
backend and needs the C++ compiler and ALSA development files at build time.

## What the package contains and requires

- Installs `/usr/bin/midi-kit`.
- Installs `README.md` under `/usr/share/doc/midi-kit/`.
- Declares hard runtime requirements on `fluidsynth` and
  `fluid-soundfont-gm` (the General MIDI SoundFont). These are real package
  `Requires:` entries, not bundled files; the build script does not install
  them, and `dnf install ./midi-kit-*.rpm` resolves both from the configured
  repositories.
- Does not bundle FluidSynth, a SoundFont, `testdata/demo.mid`, Go module
  sources, or any other upstream binary/sample. It is not a self-contained or
  offline package.
- Does not install a service or start anything at package-install time.

To smoke-test the installed CLI, use your own MIDI file or run it from a
checkout where `testdata/demo.mid` exists.

## Verify the result

```sh
rpm -qpR /path/to/midi-kit-*.rpm
rpm -qpl /path/to/midi-kit-*.rpm
```

`rpm -qpR` should show `fluidsynth` and `fluid-soundfont-gm` (plus generated
shared-library requirements), and `rpm -qpl` should show `/usr/bin/midi-kit`.
