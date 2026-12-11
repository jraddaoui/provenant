#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
# SPDX-License-Identifier: Apache-2.0
"""Lint the distributable source tree, including untracked files, without caches.

An initially untracked tree can expose a Git --no-empty-directory inconsistency
in REUSE's ignored-file discovery. Build an explicit source view without staging
or changing Git state; this also keeps dependency/build output outside coverage.
"""
from pathlib import Path
import shutil
import subprocess
import tempfile

root = Path(__file__).resolve().parents[1]
paths = subprocess.check_output(
    ["git", "-C", str(root), "ls-files", "--cached", "--others", "--exclude-standard", "-z"]
).decode().split("\0")
with tempfile.TemporaryDirectory(prefix="provenant-reuse-") as temp:
    for name in sorted(set(paths) - {""}):
        source = root / name
        if source.is_file():
            target = Path(temp) / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(source, target)
    subprocess.run(["uvx", "reuse", "--root", temp, "lint"], check=True)
