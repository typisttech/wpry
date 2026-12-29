#!/bin/sh
set -eu

cd -- "$(dirname -- "$0")"
# shellcheck source=conformance/versions.env
. ./versions.env

image=${1:-wpry-conformance:local}
tmp_dir=$(mktemp -d)
trap 'rm -rf -- "$tmp_dir"' EXIT
docker build --network none --build-arg "WORDPRESS_IMAGE=$WORDPRESS_IMAGE" \
    --label "com.typisttech.wpry.wordpress-image=$WORDPRESS_IMAGE" \
    --iidfile "$tmp_dir/image-id" --tag "$image" - < Dockerfile >&2
image_id=$(docker image inspect --format '{{.Id}}' "$(cat "$tmp_dir/image-id")")

expected="$WORDPRESS_VERSION $PHP_VERSION $LIBZIP_VERSION"
actual=$(docker run --rm --pull=never --network none "$image_id" php -r '
    require "/wordpress/wp-includes/version.php";
    echo "$wp_version ", PHP_VERSION, " ", ZipArchive::LIBZIP_VERSION;
')
if [ "$actual" != "$expected" ]; then
    printf 'Expected WordPress/PHP/libzip %s, got %s\n' "$expected" "$actual" >&2
    exit 1
fi
printf 'Prepared %s (WordPress %s, PHP %s, libzip %s)\n' "$image" "$WORDPRESS_VERSION" "$PHP_VERSION" "$LIBZIP_VERSION" >&2
printf '%s\n' "$image_id"
