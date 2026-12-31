"""Compare the WPry CLI with WordPress running in Playground."""

import json
import os
import subprocess
import sys
import tempfile
import warnings
from pathlib import Path
from zipfile import ZipFile

PLAYGROUND = "3.1.73"
VERSIONS = ["7.2", "8.5.14", "1.9.2"]  # WordPress, PHP, libzip
work = Path("_artifacts").resolve()
prepared = work / "prepared.json"
proposal = os.getenv("GITHUB_EVENT_NAME") == "schedule"


def playground(*args):
    subprocess.run([
        "npx", "-y", f"@wp-playground/cli@{version}", "run-blueprint",
        "--php=8.5", f"--mount-before-install={site}:/wordpress",
        "--blueprint=blueprint.json", *args,
    ], cwd=work, check=True)


if sys.argv[1:] == ["prepare"]:
    work.mkdir(exist_ok=True)
    site = tempfile.mkdtemp(prefix="wordpress-", dir=work)
    subprocess.run(["go", "build", "-o", work / "wpry", "../cmd/wpry"], check=True)
    version = PLAYGROUND
    if proposal:
        version = subprocess.check_output(["npm", "view", "@wp-playground/cli", "version"], text=True).strip()
    (work / "blueprint.json").write_text('{"steps":[]}')
    playground("--wp=latest" if proposal else f"--wp={VERSIONS[0]}")
    prepared.write_text(json.dumps([site, version]))
    sys.exit()

site, version = json.loads(prepared.read_text())
if not proposal and version != PLAYGROUND:
    sys.exit("Playground version changed. Run prepare again.")

steps = []
tests = []
cases = Path(tempfile.mkdtemp(dir=work))
(cases / "oracle.php").write_bytes(Path("oracle.php").read_bytes())


def add(case, filename, expected, path=None, *, fallback=False, known=None):
    folder = cases / f"{kind}-{case}"
    folder.mkdir()
    code = (f"<?php $kind='{kind}'; $case='{folder.name}'; $filename='{filename}'; "
            "require '/cases/oracle.php';")
    steps.append({"step": "runPHP", "code": code})
    tests.append((kind, folder / filename, expected, path, fallback, known))
    return folder / filename


def header(data):
    return f"/*\n{kind.title()} Name: {data['name']}\nVersion: {data['version']}\n*/\n"


for kind, main in [("plugin", "main.php"), ("theme", "style.css")]:
    first = {"name": f"First {kind}", "version": "1.0"}
    second = {"name": f"Second {kind}", "version": "2.0"}

    add("file", "custom.txt", first, "custom.txt").write_text(header(first))
    add("missing", "custom.txt", "missing").write_text("/* Version: 1 */")
    directory = add("dir", "package", first, main)
    directory.mkdir()
    (directory / main).write_text(header(first))
    (directory / ("z.php" if kind == "plugin" else "other.css")).write_text(header(second))
    (directory / "index.php").touch()

    for case, prefix, expected in [
        ("flat", "", first), ("wrapper", "pkg/", first), ("nested", "pkg/sub/", "missing"),
    ]:
        file = add(case, "input.zip", expected, main if expected == first else None)
        with ZipFile(file, "w") as z:
            z.writestr(prefix + main, header(first))
            z.writestr(prefix + "index.php", "")

    # Duplicate names trigger PclZip. WPry currently reads the first entry (#285).
    for i, (a, b) in enumerate([(first, second), (second, first)]):
        file = add(f"duplicate-{i}", "input.zip", b, main, fallback=True, known=a)
        with ZipFile(file, "w") as z, warnings.catch_warnings():
            warnings.filterwarnings("ignore", "Duplicate name")
            z.writestr(main, header(a))
            z.writestr(main, header(b))
            z.writestr("index.php", "")
    add("invalid", "input.zip", "invalid", fallback=True).write_text("broken")

(work / "blueprint.json").write_text(json.dumps({"steps": steps}))
os.environ["npm_config_offline"] = "true"
playground("--wordpress-install-mode=install-from-existing-files-if-needed", f"--mount={cases}:/cases")

for kind, file, expected, path, fallback, known in tests:
    wp = json.loads((file.parent / "result.json").read_text())
    if not proposal and wp["versions"] != VERSIONS:
        raise AssertionError(wp["versions"])
    if wp["result"] != expected or wp["fallback"] != fallback:
        raise AssertionError((file, wp, expected, fallback))

    proc = subprocess.run([work / "wpry", "-parallel", "1", file], capture_output=True)
    got = json.loads(proc.stdout)
    if proc.returncode == 0:
        result = got[kind]
    elif proc.returncode == 1 and got["error"].endswith("no header found"):
        result = "missing"
    elif proc.returncode == 1 and got["error"].startswith("invalid zip:"):
        result = "invalid"
    else:
        raise RuntimeError((file, got))
    if result != (known or wp["result"]):
        raise AssertionError((file, got, wp))
    if got.get("file") != path:
        raise AssertionError((file, got, wp, path))
    print(file.parent.name, "known difference #285" if known else "ok")

if proposal and (version != PLAYGROUND or wp["versions"] != VERSIONS):
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a") as summary:
        print("Verified upgrade candidate for `conformance/run.py`", file=summary)
        print(f"\n    PLAYGROUND = {version!r}", file=summary)
        print(f"    VERSIONS = {wp['versions']!r}", file=summary)
