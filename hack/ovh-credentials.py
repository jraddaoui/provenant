#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
# SPDX-License-Identifier: Apache-2.0
"""Generate private bootstrap files locally; never connect to a cluster."""
import argparse
import os
from pathlib import Path
import secrets

import yaml

ROOT = Path(__file__).resolve().parents[1]


def initialize(directory):
    directory = directory.expanduser().resolve()
    if directory == ROOT or ROOT in directory.parents:
        raise ValueError("credential directory must be outside the project checkout")
    if directory.exists():
        raise ValueError("directory already exists; refusing to replace credentials")
    password = secrets.token_hex(32)
    # Hyphens avoid SQL wildcard characters in database-level GRANT patterns.
    name = "jraddaoui-provenant"
    sql = (
        f"CREATE DATABASE `{name}` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;\n"
        f"CREATE USER '{name}'@'%' IDENTIFIED BY '{password}';\n"
        f"GRANT ALL PRIVILEGES ON `{name}`.* TO '{name}'@'%';\n"
    )
    secret = {
        "apiVersion": "v1", "kind": "Secret", "type": "Opaque",
        "metadata": {"name": "jraddaoui-provenant-runtime", "namespace": "provenant"},
        "stringData": {
            "PROVENANT_DATABASE_DSN": f"{name}:{password}@tcp(mysql.provenant:3306)/{name}",
        },
    }
    files = {"database.sql": sql, "runtime-secret.yaml": yaml.safe_dump(secret, sort_keys=False)}
    directory.mkdir(mode=0o700, parents=True, exist_ok=False)
    for filename, body in files.items():
        descriptor = os.open(directory / filename, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, "w") as output:
            output.write(body)
    print(f"Created private bootstrap files in {directory}; nothing applied.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    args = parser.parse_args()
    try:
        initialize(args.directory)
    except (OSError, ValueError) as error:
        parser.error(str(error))


if __name__ == "__main__":
    main()
