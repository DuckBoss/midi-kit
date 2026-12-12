# Contributing

## Versioning

To bump the version, edit [`VERSION`](VERSION) at the repository root. Keep it
to one line in `MAJOR.MINOR.PATCH` format. Every build embeds that value in the
executable, and both the RPM and DEB read `VERSION` for their package metadata.

Commit and push the `VERSION` bump before tagging a release. Tag that commit
with `v<version>` (or `<version>`), then use `git show <tag>:VERSION` to check
that the tag and file agree. Push the tag and select it when publishing the
release on GitHub. Rerunning a release workflow won't pick up later commits
on `main`.

## Tests

```sh
go test ./...
CGO_ENABLED=1 go test -tags midi ./...
go run ./testdata/generate  # regenerate testdata/demo.mid
```

The tagged run uses the RtMidi backend and needs the build prerequisites
described in [Build from source](README.md#build-from-source). The no-driver
`ports` test is skipped when a MIDI driver is compiled in.

## Publish a Windows build

Publish a GitHub release with a tag of `v<version>` (or `<version>`) matching
the `VERSION` file on the tagged commit. The
[Windows executable workflow](.github/workflows/windows.yml) checks the tag
and smoke-tests `--version`, `info`, and `tracks` on Windows before attaching
`midi-kit.exe` to the release. If the tag does not match, no executable is
attached.

To build without publishing, choose **Actions → Windows executable → Run
workflow**, then download the `midi-kit-windows-amd64` artifact from the run.

## Linux packaging and releases

The [Linux packages workflow](.github/workflows/linux.yml) builds x86-64 RPMs
for Fedora 44 and 45 and an amd64 DEB for Ubuntu 24.04 LTS. These are standalone
GitHub release packages, not official distribution packages.

The workflow runs on pull requests, pushes to `main`, manual dispatches, and
published releases. To attach the packages, publish a GitHub release with a
tag of `v<version>` (or `<version>`) matching `VERSION` on the tagged commit.
The workflow attaches the packages only after all builds pass verification.

To build without publishing, choose **Actions → Linux packages → Run
workflow**, then download the artifacts from the run:

- `midi-kit-fedora-44-x86_64`
- `midi-kit-fedora-45-x86_64`
- `midi-kit-ubuntu-24.04-amd64`

### Build packages locally

For the RPM, see the
[Fedora prerequisites](packaging/fedora/README.md#prerequisites). To build the
DEB on Ubuntu 24.04 LTS, put Go 1.24.2 or later on `PATH` and install
`build-essential`, `libasound2-dev`, and `dpkg-dev`.

From the checkout root, run `./packaging/fedora/build-rpm.sh` on Fedora or
`./packaging/debian/build-deb.sh` on Ubuntu. Both scripts write to `dist/` in
the checkout by default. To change the output directory, pass it as the
script's only argument.
