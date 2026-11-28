# Contributing

## Versioning

To bump the version, edit [`VERSION`](VERSION) at the repository root. Keep it
to one line in `MAJOR.MINOR.PATCH` format. Every build embeds that value in the
executable, and the Fedora package uses it as the RPM version.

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
