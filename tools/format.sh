#!/bin/sh
# Run this before every commit.
cd "$(dirname "$0")/.." || exit 1
gofmt -w *.go
shfmt -w -i 2 -ci -- *.sh scripts/*.sh tools/*.sh
prettier --write --log-level warn web/*.js web/*.css web/*.html web/*.webmanifest README.md compose.yml
