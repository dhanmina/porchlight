#!/bin/sh
# Looks for typing mistakes in the page, and for passwords that it counts in another way. The files stay plain JavaScript.
set -e
cd "$(dirname "$0")/.."
node tools/passwords.mjs
command -v tsc >/dev/null && exec tsc -p tools/tsconfig.json
exec npx --yes --package typescript@7 tsc -p tools/tsconfig.json
