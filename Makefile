# Version is derived from the git tag — `git describe` gives v0.1.0 at the
# tag and v0.1.0-3-gabc1234 three commits later. There is no version
# constant to hand-edit; `git tag vX.Y.Z` is the single source of truth.
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

.PHONY: install build test version

# install puts the one pellicle binary in $GOBIN; every hook is
# `pellicle hook <name>`, wired by `pellicle install`.
install:
	go install -ldflags "$(LDFLAGS)" ./cmd/pellicle

# Build a local ./pellicle with the version baked in.
build:
	go build -ldflags "$(LDFLAGS)" -o pellicle ./cmd/pellicle

test:
	go test ./...

# Print the version that a build would stamp.
version:
	@echo $(VERSION)
