#!/usr/bin/env bash
# Build a standalone (not Fedora-distributed) RPM for midi-kit.
#
# Usage: packaging/fedora/build-rpm.sh [OUTPUT_DIR]
#
# The script reads the project tree, stages only the application source,
# documentation, Go manifests, and the validated VERSION snapshot in a fresh
# scratch directory under /tmp/opencode, runs rpmbuild there, and copies the
# resulting RPM to OUTPUT_DIR (default: <project>/dist). It does not modify
# the project tree, install packages, or install the RPM.
set -euo pipefail

usage() {
    cat <<'EOF'
usage: packaging/fedora/build-rpm.sh [OUTPUT_DIR]

Build a standalone midi-kit RPM from this checkout.

Arguments:
  OUTPUT_DIR   Directory for the resulting .rpm (default: <project>/dist)

Prerequisites (not installed by this script):
  rpmbuild, golang >= 1.24.2, gcc-c++, alsa-lib-devel
  Network access if the Go module dependencies are not already cached.

The build uses CGO_ENABLED=1 and -tags midi. The RPM requires fluidsynth and
fluid-soundfont-gm at runtime; neither is bundled. This is not an official
Fedora package.
EOF
}

die() {
    printf 'build-rpm.sh: %s\n' "$*" >&2
    exit 1
}

# Load the single MAJOR.MINOR.PATCH line from the repository VERSION file into
# $version. The value reaches shell, filesystem, and RPM macro contexts, so it
# is validated first. The file may end with LF or CRLF and contain no other
# bytes; in particular, NUL bytes are rejected.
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

version_at_least() {
    local have=$1 want=$2
    [ "$(printf '%s\n%s\n' "$want" "$have" | sort -V | head -n 1)" = "$want" ]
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
spec=$script_dir/midi-kit.spec

[ -f "$spec" ] || die "missing spec file: $spec"
if [ ! -f "$repo_root/go.mod" ] || [ ! -f "$repo_root/main.go" ] || [ ! -d "$repo_root/internal" ]; then
    die "$repo_root does not look like the midi-kit project"
fi

for tool in rpmbuild go tar gzip find sort; do
    command -v "$tool" >/dev/null 2>&1 || die "required command not found: $tool"
done
if ! command -v c++ >/dev/null 2>&1 && ! command -v g++ >/dev/null 2>&1; then
    die "a C++ compiler (c++ or g++) is required (install gcc-c++)"
fi
if command -v pkg-config >/dev/null 2>&1; then
    pkg-config --exists alsa ||
        die "ALSA development files not found (install alsa-lib-devel)"
elif [ ! -f /usr/include/alsa/asoundlib.h ]; then
    die "ALSA development files not found (install alsa-lib-devel)"
fi

go_version_raw=$(go env GOVERSION 2>/dev/null || go version)
go_version=${go_version_raw#go}
go_version=${go_version%%[!0-9.]*}
[ -n "$go_version" ] || die "could not determine the Go version"
version_at_least "$go_version" 1.24.2 ||
    die "Go 1.24.2 or newer is required (found $go_version_raw)"

version_file=$repo_root/VERSION
read_version "$version_file"

if [ "$#" -eq 1 ]; then
    out_dir=$1
else
    out_dir=$repo_root/dist
fi
mkdir -p -- "$out_dir" || die "cannot create output directory: $out_dir"
out_dir=$(cd -- "$out_dir" && pwd)

scratch_root=${MIDI_KIT_RPM_SCRATCH:-/tmp/opencode}
mkdir -p -- "$scratch_root" || die "cannot create scratch directory: $scratch_root"
scratch=$(mktemp -d "$scratch_root/midi-kit-rpmbuild.XXXXXXXX") ||
    die "cannot create a scratch directory under $scratch_root"
cleanup() {
    rm -rf -- "$scratch"
}
trap cleanup EXIT

topdir=$scratch/rpmbuild
mkdir -p -- \
    "$topdir/BUILD" \
    "$topdir/BUILDROOT" \
    "$topdir/RPMS" \
    "$topdir/SOURCES" \
    "$topdir/SPECS" \
    "$topdir/SRPMS"

# Stage explicitly: application Go sources, Go manifests, docs, notices, and
# the validated root VERSION snapshot used by //go:embed.
# Excluded by construction: .git, testdata (including user MIDI files), any
# pre-existing binary, and any existing vendor directory.
stage_parent=$scratch/source
stage=$stage_parent/midi-kit-$version
mkdir -p -- "$stage/internal"
cp -- "$repo_root/go.mod" "$repo_root/go.sum" "$repo_root/README.md" "$stage/"
cp -- "$repo_root/packaging/THIRD-PARTY-NOTICES" "$stage/"
printf '%s\n' "$version" >"$stage/VERSION"

shopt -s nullglob
top_go=("$repo_root"/*.go)
if [ "${#top_go[@]}" -eq 0 ]; then
    die "no top-level Go source files found in $repo_root"
fi
cp -- "${top_go[@]}" "$stage/"

while IFS= read -r -d '' file; do
    rel=${file#"$repo_root"/}
    mkdir -p -- "$stage/$(dirname -- "$rel")"
    cp -- "$file" "$stage/$rel"
done < <(find "$repo_root/internal" -type f -name '*.go' -print0)

tar --sort=name --mtime='@0' --owner=0 --group=0 --numeric-owner \
    -C "$stage_parent" -cf - "midi-kit-$version" |
    gzip -n -9 >"$topdir/SOURCES/midi-kit-$version.tar.gz"

printf 'Building midi-kit-%s RPM in scratch %s\n' "$version" "$scratch"
if ! rpmbuild -bb \
    --define "_topdir $topdir" \
    --define "midi_kit_version $version" \
    "$spec"; then
    die "rpmbuild failed; the project tree was not modified"
fi

shopt -s nullglob
rpms=("$topdir"/RPMS/*/*.rpm)
if [ "${#rpms[@]}" -ne 1 ]; then
    die "expected exactly one RPM, found ${#rpms[@]}"
fi
rpm_path=$out_dir/$(basename -- "${rpms[0]}")
cp -f -- "${rpms[0]}" "$rpm_path"
printf 'Wrote %s\n' "$rpm_path"
