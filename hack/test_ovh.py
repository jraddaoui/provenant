#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Artefactual Systems Limited
# SPDX-License-Identifier: Apache-2.0
"""Check the application-only OVH overlay without contacting a cluster."""
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile
import tomllib
import unittest

import yaml

ROOT = Path(__file__).resolve().parents[1]
OVH = ROOT / "hack/kube/overlays/ovh"


def build(path):
    result = subprocess.run(
        ["kubectl", "kustomize", str(path)], text=True, capture_output=True, check=True,
    )
    return list(yaml.safe_load_all(result.stdout))


class ApplicationIsolation(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.objects = build(OVH)
        cls.deployments = {
            obj["metadata"]["name"]: obj for obj in cls.objects if obj["kind"] == "Deployment"
        }

    def test_only_new_application_resources_are_deployed(self):
        self.assertEqual(set(self.deployments), {
            "jraddaoui-provenant-server", "jraddaoui-provenant-ui",
        })
        self.assertEqual({obj["kind"] for obj in self.objects}, {
            "Deployment", "Service", "ConfigMap", "NetworkPolicy",
        })
        for obj in self.objects:
            self.assertEqual(obj["metadata"]["namespace"], "provenant")
            self.assertTrue(obj["metadata"]["name"].startswith("jraddaoui-"))

    def test_service_selectors_cannot_mix_passage_and_native_pods(self):
        pods = {name: obj["spec"]["template"]["metadata"]["labels"]
                for name, obj in self.deployments.items()}
        for component in ("server", "ui"):
            old = "provenant-" + component
            pods[old] = {"app": old}
            self.assertFalse(any(labels.get("app") == old for name, labels in pods.items()
                                 if name.startswith("jraddaoui-")))
        for service in (obj for obj in self.objects if obj["kind"] == "Service"):
            selector = service["spec"]["selector"]
            matched = {name for name, labels in pods.items()
                       if all(labels.get(key) == value for key, value in selector.items())}
            self.assertEqual(matched, {service["metadata"]["name"]})
            self.assertEqual(service["spec"].get("type", "ClusterIP"), "ClusterIP")
        for deployment in self.deployments.values():
            spec = deployment["spec"]
            labels = spec["template"]["metadata"]["labels"]
            self.assertTrue(all(labels.get(key) == value
                                for key, value in spec["selector"]["matchLabels"].items()))

    def test_runtime_config_has_distinct_workflows_events_and_storage(self):
        configmap = next(obj for obj in self.objects if obj["kind"] == "ConfigMap")
        config = tomllib.loads(configmap["data"]["provenant.toml"])
        self.assertEqual(config["database"]["dsn"], "")
        self.assertEqual(config["event"]["redisAddress"], "")
        self.assertEqual(config["event"]["redisChannel"], "jraddaoui-provenant-events")
        temporal = config["temporal"]
        self.assertEqual(temporal["namespace"], "jraddaoui-provenant")
        self.assertEqual(temporal["workflowQueue"], "jraddaoui-provenant-create-ocfl")
        self.assertEqual(temporal["activityQueue"], "jraddaoui-provenant-create-ocfl-sessions")
        self.assertTrue(config["storage"]["url"].startswith("s3://jraddaoui-provenant?"))
        self.assertEqual(config["storage"]["prefix"], "jraddaoui-provenant/")
        server = self.deployments["jraddaoui-provenant-server"]["spec"]["template"]["spec"]
        volume = next(volume for volume in server["volumes"] if volume["name"] == "config")
        self.assertNotIn("secret", volume)
        self.assertEqual(volume["configMap"]["name"], configmap["metadata"]["name"])

    def test_credentials_are_external_and_ui_uses_its_own_api(self):
        for name, deployment in self.deployments.items():
            pod = deployment["spec"]["template"]["spec"]
            self.assertFalse(pod["automountServiceAccountToken"])
            self.assertEqual(pod["serviceAccountName"], "default")
            container = pod["containers"][0]
            component = name.removeprefix("jraddaoui-")
            self.assertEqual(container["image"], f"ghcr.io/jraddaoui/{component}:0.2.0")
            self.assertTrue(container["resources"]["requests"])
        server = self.deployments["jraddaoui-provenant-server"]["spec"]["template"]["spec"]["containers"][0]
        env = {item["name"]: item for item in server["env"]}
        self.assertEqual(env["PROVENANT_DATABASE_DSN"]["valueFrom"]["secretKeyRef"], {
            "name": "jraddaoui-provenant-runtime", "key": "PROVENANT_DATABASE_DSN",
        })
        self.assertEqual(env["PROVENANT_EVENT_REDISADDRESS"]["valueFrom"]["secretKeyRef"]["name"], "provenant-runtime")
        self.assertEqual(env["AWS_SECRET_ACCESS_KEY"]["valueFrom"]["secretKeyRef"]["name"], "seaweedfs-secret")
        ui = self.deployments["jraddaoui-provenant-ui"]["spec"]["template"]["spec"]["containers"][0]
        env = {item["name"]: item.get("value") for item in ui["env"]}
        self.assertEqual(env["PROVENANT_API_ADDRESS"], "jraddaoui-provenant-server.provenant:9000")

    def test_local_overlay_keeps_original_names_and_selectors(self):
        local = build(ROOT / "hack/kube/overlays/local")
        for obj in local:
            if obj["kind"] == "Service" and obj["metadata"]["name"] in ("provenant-server", "provenant-ui"):
                self.assertEqual(obj["spec"]["selector"], {"app": obj["metadata"]["name"]})


class SharedEdge(unittest.TestCase):
    def test_only_new_entrypoint_is_added_and_it_does_not_capture_old_routes(self):
        values = yaml.safe_load((OVH / "edge/traefik-values.yaml").read_text())
        self.assertEqual(set(values), {"ports"})
        self.assertEqual(set(values["ports"]), {"native"})
        port = values["ports"]["native"]
        self.assertEqual(port["port"], 7443)
        self.assertEqual(port["exposedPort"], 7443)
        self.assertFalse(port["asDefault"])
        self.assertTrue(port["expose"]["default"])

    def test_new_route_reuses_auth_and_default_tls_without_replacing_them(self):
        objects = list(yaml.safe_load_all((OVH / "edge/route.yaml").read_text()))
        self.assertEqual(len(objects), 1)
        route = objects[0]
        self.assertEqual(route["kind"], "IngressRoute")
        self.assertEqual(route["metadata"]["name"], "jraddaoui-provenant")
        self.assertEqual(route["metadata"]["namespace"], "provenant")
        self.assertEqual(route["spec"]["entryPoints"], ["native"])
        self.assertEqual(route["spec"]["tls"], {})
        self.assertEqual(route["spec"]["routes"][0]["middlewares"], [{"name": "demo-auth"}])
        self.assertEqual(route["spec"]["routes"][0]["services"], [{"name": "jraddaoui-provenant-ui", "port": 80}])
        policy = next(obj for obj in build(OVH) if obj["kind"] == "NetworkPolicy")
        self.assertEqual(policy["spec"]["podSelector"]["matchLabels"], {"app": "jraddaoui-provenant-ui"})
        rule = policy["spec"]["ingress"][0]
        self.assertEqual(rule["from"][0]["namespaceSelector"]["matchLabels"], {
            "kubernetes.io/metadata.name": "passage-edge",
        })
        self.assertEqual(rule["ports"], [{"port": 80, "protocol": "TCP"}])

    def test_namespace_bootstrap_does_not_deploy_another_temporal_cluster(self):
        jobs = list(yaml.safe_load_all((OVH / "bootstrap/temporal-namespace.yaml").read_text()))
        self.assertEqual(len(jobs), 1)
        self.assertEqual(jobs[0]["kind"], "Job")
        pod = jobs[0]["spec"]["template"]["spec"]
        container = pod["containers"][0]
        self.assertEqual(container["image"], "temporalio/admin-tools:1.31.0")
        script = container["args"][0]
        self.assertIn("--namespace jraddaoui-provenant", script)
        self.assertNotIn("--namespace provenant", script)
        self.assertNotIn("delete", script)
        self.assertFalse(pod["automountServiceAccountToken"])


class PrivateCredentials(unittest.TestCase):
    def run_init(self, path):
        return subprocess.run([sys.executable, str(ROOT / "hack/ovh-credentials.py"), str(path)],
                              capture_output=True, text=True)

    def test_private_files_bind_a_new_database_and_user_without_changing_shared_credentials(self):
        with tempfile.TemporaryDirectory() as temp:
            directory = Path(temp) / "credentials"
            result = self.run_init(directory)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(stat.S_IMODE(directory.stat().st_mode), 0o700)
            self.assertEqual({p.name for p in directory.iterdir()}, {"database.sql", "runtime-secret.yaml"})
            for path in directory.iterdir():
                self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)
            secret = yaml.safe_load((directory / "runtime-secret.yaml").read_text())
            self.assertEqual(secret["metadata"], {"name": "jraddaoui-provenant-runtime", "namespace": "provenant"})
            self.assertEqual(set(secret["stringData"]), {"PROVENANT_DATABASE_DSN"})
            dsn = secret["stringData"]["PROVENANT_DATABASE_DSN"]
            match = re.fullmatch(r"jraddaoui-provenant:([a-f0-9]{64})@tcp\(mysql.provenant:3306\)/jraddaoui-provenant", dsn)
            self.assertIsNotNone(match)
            password = match[1]
            sql = (directory / "database.sql").read_text()
            self.assertIn("CREATE DATABASE `jraddaoui-provenant`", sql)
            self.assertIn("IDENTIFIED BY '" + password + "'", sql)
            self.assertIn("GRANT ALL PRIVILEGES ON `jraddaoui-provenant`.*", sql)
            self.assertNotIn("IF NOT EXISTS", sql)
            self.assertNotIn("DROP", sql)
            self.assertNotIn(password, result.stdout + result.stderr)
            original = (directory / "runtime-secret.yaml").read_bytes()
            self.assertNotEqual(self.run_init(directory).returncode, 0)
            self.assertEqual(original, (directory / "runtime-secret.yaml").read_bytes())

    def test_credentials_cannot_be_generated_inside_checkout(self):
        target = ROOT / "must-not-create-ovh-test-credentials"
        self.assertFalse(target.exists())
        result = self.run_init(target)
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(target.exists())


if __name__ == "__main__":
    unittest.main()
