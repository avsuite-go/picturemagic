# GOEXPERIMENT=simd turns on the vector package of Go, which makes the effects faster. GOEXPERIMENT=nosimd turns it off.
export GOEXPERIMENT ?= simd
export CGO_ENABLED ?= 0

.PHONY: build install test bench

# Make the program in this directory.
build:
	go build -o . ./cmd/picmagic

# Put the program in the directory of Go for programs.
install:
	go install ./cmd/picmagic

test:
	go vet ./...
	go test ./...

# Measure all versions of the functions that use most of the time.
bench:
	go test -run '^$$' -bench . github.com/avsuite-go/kernels/magick/rows
