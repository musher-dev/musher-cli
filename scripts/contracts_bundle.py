#!/usr/bin/env python3
"""Write the contracts bundle a release attaches (engineering-conventions EC-0031).

    python3 scripts/contracts_bundle.py --version X.Y.Z --tag vX.Y.Z --commit <sha> \
        [--checksums dist/checksums.txt] [--out dist/contracts]

Reads .repo/outputs.toml, takes every interface the `contracts` output
delivers, and writes to --out:

- musher-cli-contracts-<tag>.tar.gz: release.json at its root, then each
  interface's files at their paths from contracts/ (cli/commands.json, ...);
- musher-cli-contracts-<tag>.tar.gz.sha256.

release.json is the release record a consumer keeps unchanged in its vendored
copy and checks every file against (engineering-conventions
checks/schemas/release-record.schema.json). The tarball is deterministic:
sorted members, owner 0, mtime 0, so the same tree always hashes the same.

`task contracts:bundle` runs it in the release, `task contracts:check` runs it
into a temporary directory so a definition that matches nothing fails before a
release does.
"""

from __future__ import annotations

import argparse
import gzip
import hashlib
import io
import json
import pathlib
import re
import sys
import tarfile
import tomllib

ROOT = pathlib.Path(__file__).resolve().parent.parent
REPOSITORY = "musher-cli"
OUTPUT = "contracts"
BINARIES = "binaries"

VERSION_RE = re.compile(r"^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$")
COMMIT_RE = re.compile(r"^[0-9a-f]{40}$")


def sha256(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def definition_files(definition: str) -> list[pathlib.Path]:
    """Every file a definitions entry matches: a file, a directory ending in /, or a glob."""
    if definition.endswith("/"):
        base = ROOT / definition
        return sorted(p for p in base.rglob("*") if p.is_file()) if base.is_dir() else []
    if "*" in definition:
        return sorted(p for p in ROOT.glob(definition) if p.is_file())
    path = ROOT / definition
    return [path] if path.is_file() else []


def bundle_interfaces(declaration: dict, source: pathlib.Path) -> list[dict]:
    interfaces = []
    for iface in declaration.get("interfaces", []):
        if iface.get("delivered_by") != OUTPUT:
            continue
        files = [p for d in iface["definitions"] for p in definition_files(d)]
        if not files:
            sys.exit(f"ERROR: interface {iface['id']} matches no file; run 'task contracts:generate'.")
        entries = []
        for path in files:
            if source not in path.parents:
                sys.exit(f"ERROR: {path.relative_to(ROOT)} is outside {source.relative_to(ROOT)}/.")
            entries.append({"path": path.relative_to(source).as_posix(), "sha256": sha256(path.read_bytes())})
        interfaces.append(
            {
                "id": iface["id"],
                "format": iface["format"],
                "compatibility": iface["compatibility"],
                "files": entries,
            }
        )
    if not interfaces:
        sys.exit(f"ERROR: .repo/outputs.toml declares no interface delivered by '{OUTPUT}'.")
    return interfaces


def add_member(tar: tarfile.TarFile, name: str, data: bytes) -> None:
    info = tarfile.TarInfo(name)
    info.size = len(data)
    info.mode = 0o644
    info.mtime = 0
    info.uid = info.gid = 0
    info.uname = info.gname = ""
    tar.addfile(info, io.BytesIO(data))


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--version", required=True)
    parser.add_argument("--tag", required=True)
    parser.add_argument("--commit", required=True)
    parser.add_argument("--checksums", help="the binaries' checksums.txt, recorded in released_with")
    parser.add_argument("--out", default="dist/contracts")
    args = parser.parse_args()

    if not VERSION_RE.match(args.version):
        sys.exit(f"ERROR: --version {args.version!r} is not X.Y.Z.")
    if not COMMIT_RE.match(args.commit):
        sys.exit(f"ERROR: --commit {args.commit!r} is not a full commit SHA.")

    declaration = tomllib.loads((ROOT / ".repo" / "outputs.toml").read_text(encoding="utf-8"))
    output = next((o for o in declaration.get("outputs", []) if o["id"] == OUTPUT), None)
    if output is None or output.get("kind") != "bundle":
        sys.exit(f"ERROR: .repo/outputs.toml declares no '{OUTPUT}' bundle output.")
    source = (ROOT / output["source"]).resolve()

    record: dict = {
        "schema_version": 1,
        "repository": REPOSITORY,
        "output": OUTPUT,
        "version": args.version,
        "tag": args.tag,
        "commit": args.commit,
    }
    if args.checksums:
        checksums = pathlib.Path(args.checksums).read_bytes()
        record["released_with"] = [
            {
                "output": BINARIES,
                "location": f"https://github.com/musher-dev/{REPOSITORY}/releases/tag/{args.tag}",
                "digest": f"sha256:{sha256(checksums)}",
            }
        ]
    record["interfaces"] = bundle_interfaces(declaration, source)

    members = {"release.json": (json.dumps(record, indent=2) + "\n").encode()}
    for iface in record["interfaces"]:
        for entry in iface["files"]:
            members[entry["path"]] = (source / entry["path"]).read_bytes()

    out = pathlib.Path(args.out)
    out.mkdir(parents=True, exist_ok=True)
    asset = f"{REPOSITORY}-{OUTPUT}-{args.tag}.tar.gz"

    raw = io.BytesIO()
    with gzip.GzipFile(filename="", mode="wb", fileobj=raw, mtime=0) as gz:
        with tarfile.open(fileobj=gz, mode="w", format=tarfile.PAX_FORMAT) as tar:
            for name in sorted(members):
                add_member(tar, name, members[name])
    data = raw.getvalue()

    (out / asset).write_bytes(data)
    (out / f"{asset}.sha256").write_text(f"{sha256(data)}  {asset}\n", encoding="utf-8")

    files = sum(len(i["files"]) for i in record["interfaces"])
    print(f"{out / asset}: {len(record['interfaces'])} interface(s), {files} file(s)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
