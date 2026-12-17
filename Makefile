# The version comes from the git tag via `git describe`; there is no version
# constant to edit.
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

.PHONY: install build test version

# Install the pellicle binary into $GOBIN.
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
