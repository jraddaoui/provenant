#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
# SPDX-License-Identifier: Apache-2.0
"""Release checks without registry writes."""
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch
from urllib.error import HTTPError, URLError

import release

ROOT = Path(__file__).resolve().parents[1]


class ReleasePreparation(unittest.TestCase):
    def test_exact_versions_and_prereleases_have_no_v_prefix_or_aliases(self):
        for version in ("0.1.0", "1.2.3", "0.2.0-rc.1", "1.0.0-0", "1.0.0-01a"):
            with self.subTest(version=version):
                values = release.release_environment("v" + version, "Owner/Repo")
                self.assertEqual(values, {
                    "RELEASE_VERSION": version,
                    "SERVER_IMAGE": "ghcr.io/owner/repo-server:" + version,
                    "UI_IMAGE": "ghcr.io/owner/repo-ui:" + version,
                })

    def test_invalid_or_ambiguous_release_tags_are_rejected(self):
        for tag in ("0.1.0", "V0.1.0", "v01.0.0", "v1.02.0", "v1.2.03",
                    "v1.2", "v1.2.3-01", "v1.2.3-rc.01", "v1.2.3-rc..1",
                    "v1.2.3-", "v1.2.3+build", "latest", "v1.2.3\n",
                    "v1.2.3-" + "x" * 123):
            with self.subTest(tag=tag), self.assertRaises(ValueError):
                release.release_environment(tag, "owner/repo")

    def test_repository_cannot_inject_environment_entries(self):
        with self.assertRaises(ValueError):
            release.release_environment("v0.1.0", "owner/repo\nOTHER=value")


class RegistryProtection(unittest.TestCase):
    image = "ghcr.io/owner/repo-server:0.1.0"

    def auth(self):
        return io.BytesIO(b'{"token":"registry-token"}')

    def error(self, status, code="MANIFEST_UNKNOWN"):
        body = json.dumps({"errors": [{"code": code}]}).encode()
        return HTTPError("https://ghcr.io/v2/owner/repo-server/manifests/0.1.0", status, "registry error", {}, io.BytesIO(body))

    def test_only_explicit_missing_manifest_allows_publication(self):
        for code in ("MANIFEST_UNKNOWN", "NAME_UNKNOWN"):
            with self.subTest(code=code), patch.object(release, "urlopen", side_effect=[self.auth(), self.error(404, code)]) as request:
                release.check_unpublished(self.image, "actor", "workflow-token")
                auth_request = request.call_args_list[0].args[0]
                self.assertIn("repository%3Aowner%2Frepo-server%3Apull", auth_request.full_url)
                self.assertTrue(auth_request.get_header("Authorization").startswith("Basic "))
                manifest_request = request.call_args_list[1].args[0]
                self.assertEqual(manifest_request.get_header("Authorization"), "Bearer registry-token")
                self.assertIn("application/vnd.oci.image.index.v1+json", manifest_request.get_header("Accept"))

    def test_existing_image_is_never_replaced(self):
        manifest = io.BytesIO(b'{}')
        manifest.status = 200
        with patch.object(release, "urlopen", side_effect=[self.auth(), manifest]), self.assertRaisesRegex(ValueError, "already exists"):
            release.check_unpublished(self.image, "actor", "workflow-token")

    def test_auth_failure_and_missing_auth_token_stop_publication(self):
        for response in (self.error(401), self.error(403), URLError("offline"),
                         io.BytesIO(b'{"unexpected":"value"}'), io.BytesIO(b'not JSON')):
            with self.subTest(response=response), patch.object(release, "urlopen", side_effect=[response]) as request:
                with self.assertRaisesRegex(ValueError, "Cannot authenticate"):
                    release.check_unpublished(self.image, "actor", "workflow-token")
                self.assertEqual(request.call_count, 1)

    def test_registry_auth_errors_rate_limits_and_outages_are_not_absence(self):
        for response in (self.error(401), self.error(403), self.error(429), self.error(500),
                         self.error(404, "DENIED"), URLError("offline"), TimeoutError()):
            with self.subTest(response=response), patch.object(release, "urlopen", side_effect=[self.auth(), response]):
                with self.assertRaisesRegex(ValueError, "refusing to publish"):
                    release.check_unpublished(self.image, "actor", "workflow-token")

    def test_malformed_not_found_responses_stop_publication(self):
        for body in (b'not JSON', b'{}', b'[]', b'{"errors":null}', b'{"errors":[{}]}',
                     b'{"errors":[{"code":"MANIFEST_UNKNOWN"},{"code":"DENIED"}]}'):
            error = HTTPError("https://ghcr.io/", 404, "not found", {}, io.BytesIO(body))
            with self.subTest(body=body), patch.object(release, "urlopen", side_effect=[self.auth(), error]):
                with self.assertRaisesRegex(ValueError, "Cannot confirm"):
                    release.check_unpublished(self.image, "actor", "workflow-token")

    def test_bad_image_or_missing_credentials_never_contact_registry(self):
        for image, username, password in (("example.org/repo:0.1.0", "actor", "secret"),
                                         (self.image, "", "secret"), (self.image, "actor", "")):
            with self.subTest(image=image, username=username), patch.object(release, "urlopen") as request:
                with self.assertRaises(ValueError):
                    release.check_unpublished(image, username, password)
                request.assert_not_called()


class ReleaseCommand(unittest.TestCase):
    def prepare(self, tag):
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "env"
            summary = Path(tmp) / "summary"
            env = dict(os.environ, GITHUB_REF_NAME=tag,
                       GITHUB_REPOSITORY="jraddaoui/provenant",
                       GITHUB_ENV=str(output), GITHUB_STEP_SUMMARY=str(summary))
            result = subprocess.run(
                ["python3", str(ROOT / "hack/release.py"), "prepare"],
                env=env, text=True, capture_output=True,
            )
            return result, output.read_text() if output.exists() else "", summary.read_text() if summary.exists() else ""

    def test_prepare_exports_both_images_and_version(self):
        result, values, summary = self.prepare("v0.1.0-rc.1")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(dict(line.split("=", 1) for line in values.splitlines()), {
            "RELEASE_VERSION": "0.1.0-rc.1",
            "SERVER_IMAGE": "ghcr.io/jraddaoui/provenant-server:0.1.0-rc.1",
            "UI_IMAGE": "ghcr.io/jraddaoui/provenant-ui:0.1.0-rc.1",
        })
        self.assertIn("0.1.0-rc.1", summary)

    def test_invalid_tag_exits_without_exporting_images(self):
        result, values, summary = self.prepare("v1.2.3+build")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Release check failed", result.stderr)
        self.assertEqual(values, "")
        self.assertEqual(summary, "")

    def test_check_refuses_release_when_either_image_exists(self):
        for existing in ("SERVER_IMAGE", "UI_IMAGE"):
            env = {
                "SERVER_IMAGE": "ghcr.io/jraddaoui/provenant-server:0.1.0",
                "UI_IMAGE": "ghcr.io/jraddaoui/provenant-ui:0.1.0",
                "GITHUB_ACTOR": "actor", "GITHUB_TOKEN": "workflow-token",
            }
            def check(image, username, password):
                if image == env[existing]:
                    raise ValueError("already exists")
            with self.subTest(existing=existing), patch.dict(os.environ, env), \
                    patch("sys.argv", ["release.py", "check"]), \
                    patch.object(release, "check_unpublished", side_effect=check):
                with self.assertRaisesRegex(ValueError, "already exists"):
                    release.main()


if __name__ == "__main__":
    unittest.main()
