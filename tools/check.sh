#!/bin/sh
# Looks for typing mistakes in the page. The files stay plain JavaScript.
set -e
cd "$(dirname "$0")/.."
command -v tsc >/dev/null && exec tsc -p tools/tsconfig.json
exec npx --yes --package typescript@7 tsc -p tools/tsconfig.json
