#!/bin/sh
set -eu

cd -- "$(dirname -- "$0")/.."
export GOWORK=off

tmp_dir=$(mktemp -d "${TMPDIR:-/tmp}/wpry-conformance.XXXXXXXXXX")
image_tag=wpry-conformance:${tmp_dir##*/}
cleanup() {
    rm -rf -- "$tmp_dir"
    if docker image inspect "$image_tag" >/dev/null 2>&1; then
        docker image rm "$image_tag" >/dev/null
    fi
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

# Hold this run's image ID under a private tag until the suite exits.
image_id=$(./conformance/prepare.sh "$image_tag")
go mod download
(cd conformance && go mod download)

wpry_bin=$(cd -- "$tmp_dir" && pwd)/wpry
go build -o "$wpry_bin" ./cmd/wpry

cd conformance
GOPROXY=off WPRY_BIN="$wpry_bin" WPRY_ORACLE_IMAGE_ID="$image_id" go test -count=1 -v ./...
