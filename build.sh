#!/bin/sh
# Makes one file, "porchlight", that needs nothing else on the server.
set -e
cd "$(dirname "$0")"
# Browsers keep the page until the version changes, so every build needs its own.
version=${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo "dev-$(date +%Y%m%d-%H%M)")}
CGO_ENABLED=1 go build -trimpath -tags 'netgo osusergo sqlite_omit_load_extension' \
  -ldflags "-s -w -X github.com/dhanmina/porchlight/app.Version=$version -extldflags '-static'" -o porchlight .
echo "Built porchlight $version"
