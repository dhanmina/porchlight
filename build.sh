#!/bin/sh
# Makes one file, "porchlight", that needs nothing else on the server.
set -e
cd "$(dirname "$0")"
version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
CGO_ENABLED=1 go build -trimpath -tags 'netgo osusergo sqlite_omit_load_extension' \
  -ldflags "-s -w -X main.version=$version -extldflags '-static'" -o porchlight .
echo "Built porchlight $version"
