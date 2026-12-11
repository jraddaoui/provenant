#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
# SPDX-License-Identifier: Apache-2.0
"""Prepare exact release tags and refuse to overwrite existing GHCR versions."""
import argparse
import base64
import json
import os
import re
import sys
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode
from urllib.request import Request, urlopen

NUMBER = r"(?:0|[1-9][0-9]*)"
IDENTIFIER = rf"(?:{NUMBER}|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*)"
VERSION = rf"{NUMBER}\.{NUMBER}\.{NUMBER}(?:-{IDENTIFIER}(?:\.{IDENTIFIER})*)?"
MANIFEST_TYPES = ", ".join((
    "application/vnd.oci.image.index.v1+json",
    "application/vnd.oci.image.manifest.v1+json",
    "application/vnd.docker.distribution.manifest.list.v2+json",
    "application/vnd.docker.distribution.manifest.v2+json",
))


def release_environment(tag: str, repository: str) -> dict[str, str]:
    if not 2 <= len(tag) <= 129 or not re.fullmatch("v" + VERSION, tag):
        raise ValueError("Release tags must be vMAJOR.MINOR.PATCH with an optional SemVer prerelease; build metadata (+) is not supported.")
    repository = repository.lower()
    if not re.fullmatch(r"[a-z0-9_.-]+/[a-z0-9_.-]+", repository):
        raise ValueError("GITHUB_REPOSITORY must be owner/name.")
    version = tag[1:]
    return {
        "RELEASE_VERSION": version,
        "SERVER_IMAGE": f"ghcr.io/{repository}-server:{version}",
        "UI_IMAGE": f"ghcr.io/{repository}-ui:{version}",
    }


def check_unpublished(image: str, username: str, password: str) -> None:
    match = re.fullmatch(rf"ghcr\.io/([a-z0-9_.-]+/[a-z0-9_.-]+):({VERSION})", image)
    if not match or not username or not password:
        raise ValueError("An exact GHCR release image and registry credentials are required.")
    repository, version = match.groups()
    query = urlencode({"service": "ghcr.io", "scope": f"repository:{repository}:pull"})
    credentials = base64.b64encode(f"{username}:{password}".encode()).decode()
    request = Request(f"https://ghcr.io/token?{query}",
                      headers={"Authorization": f"Basic {credentials}"})
    try:
        with urlopen(request, timeout=30) as response:
            data = json.load(response)
        token = data.get("token") if isinstance(data, dict) else None
        if not isinstance(token, str) or not token:
            raise ValueError("Registry authentication did not return a token.")
    except (OSError, ValueError) as error:
        raise ValueError(f"Cannot authenticate to check {image}; refusing to publish.") from error

    request = Request(f"https://ghcr.io/v2/{repository}/manifests/{version}", headers={
        "Authorization": f"Bearer {token}", "Accept": MANIFEST_TYPES,
    })
    try:
        with urlopen(request, timeout=30) as response:
            if response.status != 200:
                raise ValueError(f"Unexpected registry response for {image}; refusing to publish.")
    except HTTPError as error:
        # A missing manifest is the only permission to proceed. Authentication,
        # rate limits, outages and malformed responses must not look like absence.
        with error:
            if error.code == 404:
                try:
                    data = json.load(error)
                    errors = data.get("errors", []) if isinstance(data, dict) else []
                    if isinstance(errors, list) and errors and all(
                        isinstance(item, dict) and item.get("code") in {"MANIFEST_UNKNOWN", "NAME_UNKNOWN"}
                        for item in errors
                    ):
                        return
                except (OSError, ValueError):
                    pass
        raise ValueError(f"Cannot confirm {image} is unused (registry HTTP {error.code}); refusing to publish.") from error
    except (URLError, OSError) as error:
        raise ValueError(f"Cannot reach the registry to check {image}; refusing to publish.") from error
    raise ValueError(f"{image} already exists. Publish a new version instead of replacing it.")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("prepare", "check"))
    args = parser.parse_args()
    if args.command == "prepare":
        values = release_environment(os.environ["GITHUB_REF_NAME"], os.environ["GITHUB_REPOSITORY"])
        with open(os.environ["GITHUB_ENV"], "a") as output:
            for name, value in values.items():
                output.write(f"{name}={value}\n")
        with open(os.environ["GITHUB_STEP_SUMMARY"], "a") as summary:
            summary.write(f"Release `{values['RELEASE_VERSION']}`\n\n")
    else:
        for name in ("SERVER_IMAGE", "UI_IMAGE"):
            check_unpublished(os.environ[name], os.environ["GITHUB_ACTOR"], os.environ["GITHUB_TOKEN"])


if __name__ == "__main__":
    try:
        main()
    except (KeyError, OSError, ValueError) as error:
        sys.exit(f"Release check failed: {error}")
