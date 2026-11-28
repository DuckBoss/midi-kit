#!/usr/bin/env bash
# Build a local (not Debian-distributed) .deb for midi-kit.
#
# Usage: packaging/debian/build-deb.sh [OUTPUT_DIR]
#
# The script stages the application source and the validated VERSION snapshot
# in a fresh scratch directory under /tmp/opencode, builds a native binary
# there, and writes the resulting Debian package to OUTPUT_DIR (default:
# <project>/dist). It does not modify the project tree, install packages, or
# install the .deb.
set -euo pipefail

usage() {
    cat <<'EOF'
usage: packaging/debian/build-deb.sh [OUTPUT_DIR]

Build a local midi-kit Debian package from this checkout.

Arguments:
  OUTPUT_DIR   Directory for the resulting .deb (default: <project>/dist)

Prerequisites (not installed by this script):
  dpkg-dev (dpkg-deb, dpkg-shlibdeps), Go (at least the version in go.mod),
  and the C/C++ compiler and ALSA development files needed by the RtMidi
  backend. On Ubuntu or Debian:
    sudo apt install build-essential libasound2-dev dpkg-dev
  Network access is needed if the Go module dependencies are not cached.

The package requires fluidsynth and fluid-soundfont-gm at runtime; neither is
bundled. This is a local package, not a Debian or Ubuntu package, and the
project declares no license.
EOF
}

die() {
    printf 'build-deb.sh: %s\n' "$*" >&2
    exit 1
}

# Load the single MAJOR.MINOR.PATCH line from the repository VERSION file into
# $version. The value reaches shell, filesystem, and Debian control contexts,
# so it is validated first. The file may end with LF or CRLF and contain no
# other bytes; in particular, NUL bytes are rejected.
read_version() {
    local file=$1 contents
    local version_re=$'^([0-9]+\\.[0-9]+\\.[0-9]+)(\r?\n)?$'
    [ -f "$file" ] || die "missing version file: $file"
    [ -r "$file" ] || die "cannot read version file: $file"
    # read -d '' returns success only when it finds a NUL delimiter. At EOF it
    # returns nonzero and still stores every byte, so the regex sees full text.
    if IFS= read -r -d '' contents <"$file"; then
        die "invalid version file: $file contains a NUL byte"
    fi
    if [[ $contents =~ $version_re ]]; then
        version=${BASH_REMATCH[1]}
    else
        die "invalid version file: $file must contain one MAJOR.MINOR.PATCH line with optional LF or CRLF"
    fi
}

case "${1:-}" in
    -h|--help)
        usage
        exit 0
        ;;
esac
[ "$#" -le 1 ] || die "too many arguments (try --help)"

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
repo_root=$(cd -- "$script_dir/../.." && pwd)
notices=$repo_root/packaging/THIRD-PARTY-NOTICES

if [ ! -f "$repo_root/go.mod" ] || [ ! -f "$repo_root/main.go" ] || [ ! -d "$repo_root/internal" ]; then
    die "$repo_root does not look like the midi-kit project"
fi
[ -f "$notices" ] || die "missing third-party notices: $notices"

for tool in dpkg dpkg-deb dpkg-shlibdeps go; do
    command -v "$tool" >/dev/null 2>&1 || die "required command not found: $tool"
done

version_file=$repo_root/VERSION
read_version "$version_file"

if [ "$#" -eq 1 ]; then
    out_dir=$1
else
    out_dir=$repo_root/dist
fi
mkdir -p -- "$out_dir" || die "cannot create output directory: $out_dir"
out_dir=$(cd -- "$out_dir" && pwd)

dpkg_arch=$(dpkg --print-architecture)
[ -n "$dpkg_arch" ] || die "dpkg --print-architecture returned an empty architecture"

# Build for the architecture Debian thinks this host is, but only when that
# matches the native Go architecture, so the control file's Architecture field
# is honest. GOOS and GOARCH are explicit to ignore inherited cross-build
# settings.
go_arch=$(go env GOHOSTARCH)
[ -n "$go_arch" ] || die "could not determine the native Go architecture"
case "$go_arch:$dpkg_arch" in
    amd64:amd64|arm64:arm64|386:i386|arm:armhf|ppc64le:ppc64el|s390x:s390x|riscv64:riscv64|loong64:loong64)
        ;;
    *)
        die "unsupported native architecture pair: GOARCH=$go_arch, dpkg architecture=$dpkg_arch"
        ;;
esac

scratch_root=${MIDI_KIT_DEB_SCRATCH:-${TMPDIR:-/tmp/opencode}}
mkdir -p -- "$scratch_root" || die "cannot create scratch directory: $scratch_root"
scratch=$(mktemp -d "$scratch_root/midi-kit-debbuild.XXXXXXXX") ||
    die "cannot create a scratch directory under $scratch_root"
cleanup() {
    rm -rf -- "$scratch"
}
trap cleanup EXIT

# Stage only application Go sources, Go manifests, and the validated VERSION
# snapshot used by //go:embed. .git, testdata, and pre-existing binaries are
# excluded by construction. README.md is copied directly into the package.
stage=$scratch/midi-kit-$version
mkdir -p -- "$stage"
cp -- "$repo_root"/*.go "$repo_root/go.mod" "$repo_root/go.sum" "$stage/"
cp -a -- "$repo_root/internal" "$stage/"
printf '%s\n' "$version" >"$stage/VERSION"

printf 'Building midi-kit_%s_%s.deb in scratch %s\n' "$version" "$dpkg_arch" "$scratch"
if ! (
    cd -- "$stage"
    export GOFLAGS=
    CGO_ENABLED=1 GOTOOLCHAIN=local GOOS=linux GOARCH="$go_arch" \
        go build -buildvcs=false -mod=readonly -trimpath -tags midi \
        -ldflags='-s -w' -o "$scratch/midi-kit" .
); then
    die "go build failed; the project tree was not modified"
fi

# Build the package root inside a minimal Debian source-tree context so that
# dpkg-shlibdeps can map the binary's shared libraries to package
# dependencies. Nothing from this tree is installed on the host.
dep_work=$scratch/deb
pkg_root=$dep_work/debian/midi-kit
mkdir -p -- "$pkg_root/DEBIAN"
cat >"$dep_work/debian/control" <<EOF
Source: midi-kit
Section: sound
Priority: optional
Maintainer: Jason Jerome <me@duckhuggles.com>
Standards-Version: 4.6.2

Package: midi-kit
Architecture: $dpkg_arch
Description: inspect and play Standard MIDI Files
 Scratch control paragraph used only to give dpkg-shlibdeps a package context.
EOF

binary=$pkg_root/usr/bin/midi-kit
install -D -m 0755 "$scratch/midi-kit" "$binary"
install -D -m 0644 "$notices" "$pkg_root/usr/share/doc/midi-kit/copyright"
install -D -m 0644 "$repo_root/README.md" "$pkg_root/usr/share/doc/midi-kit/README.md"

shlibs_output=$(
    cd -- "$dep_work" &&
        dpkg-shlibdeps -O -e"$binary"
) || die "dpkg-shlibdeps failed; the project tree was not modified"
shlibs_depends=$(printf '%s\n' "$shlibs_output" | sed -n 's/^shlibs:Depends=//p')
[ -n "$shlibs_depends" ] ||
    die "dpkg-shlibdeps did not report any shared-library dependencies"

cat >"$pkg_root/DEBIAN/control" <<EOF
Package: midi-kit
Version: $version
Section: sound
Priority: optional
Architecture: $dpkg_arch
Maintainer: Jason Jerome <me@duckhuggles.com>
Depends: fluidsynth, fluid-soundfont-gm, $shlibs_depends
Description: inspect and play Standard MIDI Files
 midi-kit inspects Standard MIDI Files and plays them through an ALSA
 sequencer MIDI output port. This build includes the RtMidi backend.
 .
 It requires FluidSynth and a General MIDI SoundFont at runtime. It does
 not bundle either.
EOF

deb_name=midi-kit_${version}_${dpkg_arch}.deb
built_deb=$scratch/$deb_name
if ! dpkg-deb --root-owner-group --build "$pkg_root" "$built_deb"; then
    die "dpkg-deb failed; the project tree was not modified"
fi

deb_path=$out_dir/$deb_name
cp -f -- "$built_deb" "$deb_path"
printf 'Wrote %s\n' "$deb_path"
