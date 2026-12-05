"""Package a release binary, checking it works outside the source tree."""

import argparse
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile
import zipfile

TARGETS = [
    "aarch64-apple-darwin",
    "aarch64-unknown-linux-musl",
    "armv7-unknown-linux-musleabihf",
    "x86_64-unknown-linux-gnu",
    "x86_64-pc-windows-msvc",
]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", choices=TARGETS)
    parser.add_argument("tag")
    parser.add_argument(
        "--runner",
        default="",
        help="Optional emulator/runner prefix for cross-compiled targets (e.g. qemu-aarch64)",
    )
    args = parser.parse_args()
    root = Path(__file__).resolve().parent.parent
    dist = root / "dist"
    dist.mkdir(exist_ok=True)
    name = f"tgw-{args.tag}-{args.target}"
    is_windows = args.target.endswith("msvc")
    executable = "tgw.exe" if is_windows else "tgw"

    with tempfile.TemporaryDirectory() as temporary:
        package = Path(temporary) / name
        package.mkdir()
        binary = package / executable
        shutil.copy2(root / "target" / args.target / "release" / executable, binary)
        for document in ("README.md", "LICENSE"):
            shutil.copy2(root / document, package)
        (package / "examples").mkdir()
        for example in ("transfer", "asm", "hls", "gtl"):
            shutil.copy2(root / "examples" / f"{example}.tgw", package / "examples")

        cmd = ([args.runner] if args.runner else []) + [str(binary)]

        version = subprocess.check_output(cmd + ["--version"], cwd=package, text=True)
        assert version.strip() == args.tag.removeprefix("v"), version

        help_text = subprocess.check_output(cmd + ["--help"], cwd=package, text=True)
        assert "--convert" in help_text and "--indent" in help_text, help_text
        assert "--view" not in help_text and "--watch" not in help_text, help_text

        converted = subprocess.check_output(
            cmd + ["examples/transfer.tgw", "--convert"], cwd=package, text=True
        )
        assert converted.lstrip().startswith("@wvf"), converted

        for example in ("transfer", "asm", "hls", "gtl"):
            svg = subprocess.check_output(
                cmd + [f"examples/{example}.tgw"], cwd=package
            )
            assert b"<svg" in svg and b"</svg>" in svg, example

        if is_windows:
            archive = dist / f"{name}.zip"
            with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as output:
                for path in sorted(package.rglob("*")):
                    if path.is_file():
                        output.write(path, path.relative_to(package.parent))
        else:
            archive = dist / f"{name}.tar.gz"
            with tarfile.open(archive, "w:gz") as output:
                output.add(package, arcname=name)
        print(f"Packaged {archive.name}; version, help, convert, and all four renders passed")


if __name__ == "__main__":
    main()
