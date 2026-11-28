GO ?= go

.PHONY: build build-midi build-midicat

build:
	CGO_ENABLED=0 $(GO) build .

build-midi:
	CGO_ENABLED=1 $(GO) build -tags midi .

build-midicat:
	CGO_ENABLED=0 $(GO) build -tags midicat .
