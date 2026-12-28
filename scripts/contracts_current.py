#!/usr/bin/env python3
"""Compare the pinned platform API contracts with the release production runs.

Usage: contracts_current.py [VERSION_URL]

There is one pin for each API this program calls (internal/policy/apis_test.go).
The source is the public version endpoint, because this repository's CI has no
credential to read the API's releases with. A release that is cut and not yet in
production is therefore not seen, and a pin may be ahead of production.

A release number covers the whole platform API. A pin that is behind may still
have the same contract, so read what changed before you move it.

Exit codes: 0 no pin is a major release behind, 1 one is, 2 it could not tell.
"""

from __future__ import annotations

import json
import pathlib
import re
import sys
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parent.parent
VERSION_URL = "https://api.musher.dev/version"

PINS = {
    "public": "internal/client/testdata/public-contract.json",
    "runner": "contracts/vendor/platform-api/vendored.json",
    "chat-bridge": "contracts/vendor/platform-api/chat-bridge.json",
}


def release(document: object) -> tuple[int, int, int]:
    """Return the release a JSON document names in its version member."""
    version = document.get("version") if isinstance(document, dict) else None
    match = re.fullmatch(r"(\d+)\.(\d+)\.(\d+)", version if isinstance(version, str) else "")
    if not match:
        raise ValueError(f"no release number in version: {version!r}")

    return int(match[1]), int(match[2]), int(match[3])


def main() -> int:
    url = sys.argv[1] if len(sys.argv) > 1 else VERSION_URL

    try:
        request = urllib.request.Request(url, headers={"User-Agent": "contracts-current"})
        with urllib.request.urlopen(request, timeout=30) as response:
            deployed = release(json.load(response))

        pins = {name: release(json.loads((ROOT / path).read_text(encoding="utf-8"))) for name, path in PINS.items()}
    except (OSError, ValueError) as err:
        print(f"cannot compare the pinned contracts with {url}: {err}", file=sys.stderr)
        return 2

    print(f"production runs {'.'.join(map(str, deployed))}")

    behind = False

    for name, pin in pins.items():
        if pin[0] < deployed[0]:
            state, behind = "BEHIND by a major release", True
        elif pin < deployed:
            state = "behind, within one major release"
        elif pin > deployed:
            state = "ahead of production"
        else:
            state = "current"

        print(f"{name}: {'.'.join(map(str, pin))}, {state} ({PINS[name]})")

    return 1 if behind else 0


if __name__ == "__main__":
    sys.exit(main())
