#!/usr/bin/env python3

import json
import re
import subprocess
from html.parser import HTMLParser
from pathlib import Path
from tempfile import TemporaryDirectory
from urllib.request import urlopen


WORDPRESS_RELEASES = "https://api.wordpress.org/core/version-check/1.7/"
PHP_COMPATIBILITY = (
    "https://make.wordpress.org/core/handbook/references/"
    "php-compatibility-and-wordpress-versions/"
)
PHP_RELEASES = "https://www.php.net/releases/index.php?json=1"


class TableRows(HTMLParser):
    def __init__(self):
        super().__init__()
        self.rows = []
        self.cell = None

    def handle_starttag(self, tag, attrs):
        if tag == "tr":
            self.rows.append([])
        elif tag in {"th", "td"} and self.rows:
            self.cell = []

    def handle_data(self, data):
        if self.cell is not None:
            self.cell.append(data)

    def handle_endtag(self, tag):
        if tag in {"th", "td"} and self.cell is not None:
            self.rows[-1].append("".join(self.cell).strip())
            self.cell = None


def fetch(url):
    with urlopen(url, timeout=30) as response:
        return response.read().decode("utf-8")


def latest_wordpress():
    offers = json.loads(fetch(WORDPRESS_RELEASES))["offers"]
    for offer in offers:
        version = offer["version"]
        if offer["response"] == "upgrade" and re.fullmatch(r"\d+\.\d+(?:\.\d+)?", version):
            return version
    raise SystemExit("The WordPress release API did not offer a stable upgrade.")


def latest_compatible_php(wordpress):
    wordpress_branch = ".".join(wordpress.split(".")[:2])
    table = TableRows()
    table.feed(fetch(PHP_COMPATIBILITY))
    headers = next((row for row in table.rows if row[:1] == ["WP / PHP Version"]), [])
    support = next((row for row in table.rows if row[:1] == [wordpress_branch]), [])
    if not headers or len(headers) != len(support):
        raise SystemExit(f"The PHP compatibility table has no row for WordPress {wordpress_branch}.")

    php_releases = json.loads(fetch(PHP_RELEASES))
    stable_branches = {
        branch
        for release in php_releases.values()
        for branch in release.get("supported_versions", [])
    }
    candidates = [
        branch
        for branch, status in zip(headers[1:], support[1:])
        if status == "Y" and branch in stable_branches
    ]
    if not candidates:
        raise SystemExit(f"No stable PHP branch is listed as supported by WordPress {wordpress_branch}.")

    branch = max(candidates, key=lambda version: tuple(map(int, version.split("."))))
    version = json.loads(fetch(f"{PHP_RELEASES}&version={branch}"))["version"]
    if not re.fullmatch(rf"{re.escape(branch)}\.\d+", version):
        raise SystemExit(f"The PHP release API did not return a stable patch for PHP {branch}.")
    return branch, version


def checked_image(wordpress, php_branch, php):
    tag = f"docker.io/library/wordpress:{wordpress}-php{php_branch}-fpm-alpine"
    manifest = json.loads(subprocess.check_output([
        "docker", "buildx", "imagetools", "inspect", "--format", "{{json .Manifest}}", tag,
    ], text=True))
    architectures = {
        item["platform"]["architecture"]
        for item in manifest["manifests"]
        if item["platform"]["os"] == "linux"
    }
    if not {"amd64", "arm64"} <= architectures:
        raise SystemExit(f"{tag} needs to support both Linux amd64 and arm64.")

    digest = manifest["digest"]
    if not re.fullmatch(r"sha256:[0-9a-f]{64}", digest):
        raise SystemExit(f"{tag} did not resolve to a SHA-256 digest.")
    image = f"{tag}@{digest}"
    observed_wordpress, observed_php, libzip = subprocess.check_output([
        "docker", "run", "--rm", "--network", "none", "--entrypoint", "php", image, "-r",
        'require "/usr/src/wordpress/wp-includes/version.php"; '
        'echo "$wp_version ", PHP_VERSION, " ", ZipArchive::LIBZIP_VERSION;',
    ], text=True).split()
    if (observed_wordpress, observed_php) != (wordpress, php):
        raise SystemExit(
            f"{tag} contains WordPress {observed_wordpress} and PHP {observed_php}. "
            f"Expected WordPress {wordpress} and PHP {php}."
        )
    if not re.fullmatch(r"\d+\.\d+\.\d+", libzip):
        raise SystemExit(f"Unexpected libzip version {libzip!r} in {tag}.")
    return image, libzip


def main():
    wordpress = latest_wordpress()
    php_branch, php = latest_compatible_php(wordpress)
    image, libzip = checked_image(wordpress, php_branch, php)
    pins = Path(__file__).with_name("versions.env")
    content = (
        "# Updated by conformance/update.py.\n"
        f"WORDPRESS_VERSION={wordpress}\n"
        f"PHP_VERSION={php}\n"
        f"LIBZIP_VERSION={libzip}\n"
        f"WORDPRESS_IMAGE={image}\n"
    )
    if pins.read_text(encoding="utf-8") == content:
        print("The WordPress environment pins are current.")
        return

    with TemporaryDirectory(dir=pins.parent) as temp:
        candidate = Path(temp) / pins.name
        candidate.write_text(content, encoding="utf-8")
        candidate.replace(pins)
    print(f"Pinned WordPress {wordpress}, PHP {php} and libzip {libzip}.")


if __name__ == "__main__":
    main()
