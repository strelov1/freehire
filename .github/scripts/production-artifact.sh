#!/usr/bin/env bash
set -euo pipefail

out=${1:?output directory required}
mkdir -p "$out/bin"
git rev-parse HEAD > "$out/revision"
workers=()
while IFS= read -r worker; do
  workers+=("./cmd/$worker")
done < .github/scripts/production-workers.txt

go build -buildvcs=true -ldflags='-s -w' -o "$out/bin/hire-api" ./cmd/server
go build -buildvcs=true -ldflags='-s -w' -o "$out/bin/" "${workers[@]}"
go list -deps -f '{{if not .Standard}}{{.Dir}}{{end}}' ./cmd/facetd |
  sed -n "s|^$(pwd -P)/||p" > "$out/facetd-sources"

pnpm --dir design-system install --frozen-lockfile
pnpm --dir design-system run build
pnpm --dir web install --frozen-lockfile
pnpm --dir web run build
pnpm --dir web prune --prod
pnpm --dir design-system prune --prod

test -f web/build/index.js
assets=$(find web/build/client/_app -type f | wc -l)
test "$assets" -ge 100
tar -I 'zstd -T2 -3' -cf "$out/release.tar.zst" \
  -C "$out" revision bin facetd-sources \
  -C "$(pwd -P)" web/build web/node_modules design-system/dist design-system/node_modules
