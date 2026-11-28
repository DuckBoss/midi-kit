# Standalone package recipe for midi-kit, built from this checkout.
#
# This is not an official Fedora package. LicenseRef-Unspecified records that
# midi-kit does not declare a project license; see the separate notices for
# the licenses of bundled third-party code.
%global debug_package %{nil}

Name:           midi-kit
Version:        %{midi_kit_version}
Release:        1%{?dist}
Summary:        Inspect and play Standard MIDI Files

License:        LicenseRef-Unspecified

Source0:        %{name}-%{version}.tar.gz

# The toolchain requirements are real: the binary uses the RtMidi backend,
# which is CGO and needs a C++ compiler and the ALSA development files.
BuildRequires:  golang >= 1.24.2
BuildRequires:  gcc-c++
BuildRequires:  alsa-lib-devel

# Hard runtime requirements. FluidSynth and a General MIDI SoundFont are not
# bundled in this RPM; installing it pulls both packages from the repository.
Requires:       fluidsynth
Requires:       fluid-soundfont-gm

%description
midi-kit inspects Standard MIDI Files and plays them through an ALSA
sequencer MIDI output port. This build includes the RtMidi backend.

This package does not bundle FluidSynth, a SoundFont, or Go module sources;
the fluidsynth and fluid-soundfont-gm packages are required at runtime.

%prep
%setup -q

%build
# Keep ambient Go flags out of the package build.
export GOFLAGS=
CGO_ENABLED=1 GOTOOLCHAIN=local \
    go build -buildvcs=false -mod=readonly -trimpath -tags midi \
    -ldflags='-s -w' -o midi-kit .

%install
install -D -m 0755 midi-kit %{buildroot}%{_bindir}/midi-kit

%files
%{_bindir}/midi-kit
%license THIRD-PARTY-NOTICES
%doc README.md
