# SPDX-License-Identifier: Apache-2.0
"""Tests of the pure parts of the chart install check."""

import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts"))

import chart_install  # noqa: E402 - after the path above


class Layouts(unittest.TestCase):
    def test_both_layouts_have_a_values_file_that_exists(self) -> None:
        for values, _ in chart_install.LAYOUTS.values():
            self.assertTrue((chart_install.CHART / "ci" / values).is_file(), values)

    def test_every_layout_asks_both_sites(self) -> None:
        for _, expectations in chart_install.LAYOUTS.values():
            self.assertEqual({e.component for e in expectations}, {"docs", "landing"})


class NegativeCase(unittest.TestCase):
    def test_the_patch_points_the_service_at_a_port_without_a_listener(self) -> None:
        command = chart_install.break_service_command("docs")
        self.assertIn(chart_install.service_name("docs"), command)
        self.assertIn(f'"targetPort":{chart_install.WRONG_PORT}', command[-1])
        self.assertNotEqual(chart_install.WRONG_PORT, 3000)


class Diagnosis(unittest.TestCase):
    def test_a_failed_test_prints_the_pods_their_description_and_their_logs(self) -> None:
        commands = [" ".join(c) for c in chart_install.diagnostic_commands("ns")]
        self.assertTrue(any(c.endswith("get pods --output wide") for c in commands))
        self.assertTrue(any("describe pods" in c for c in commands))
        self.assertTrue(any("logs" in c and "--all-containers" in c for c in commands))
        self.assertTrue(any("get events" in c for c in commands))
        self.assertTrue(all("--namespace ns" in c for c in commands))


class Commands(unittest.TestCase):
    def test_the_install_uses_the_local_image_and_never_pulls(self) -> None:
        command = chart_install.install_command("hosts-values.yaml")
        self.assertIn("docs.imagePullPolicy=Never", command)
        self.assertIn("docs.imageTag=local", command)
        self.assertIn("docs.imageRepository=localhost/enablebanking-go-docs", command)
        self.assertIn("landing.imagePullPolicy=Never", command)
        self.assertIn("landing.imageRepository=localhost/enablebanking-go-landing", command)

    def test_the_install_leaves_out_the_httproutes_that_the_cluster_cannot_hold(self) -> None:
        self.assertIn("httpRouteEnabled=false", chart_install.install_command("hosts-values.yaml"))

    def test_the_images_are_built_on_the_base_of_their_containerfiles(self) -> None:
        commands = chart_install.build_commands("podman")
        self.assertEqual(len(commands), 2)
        for command in commands:
            self.assertNotIn("--build-arg", command)
            self.assertEqual(command[-1], ".")


class Cluster(unittest.TestCase):
    def test_the_cluster_image_is_pinned_by_tag_and_digest(self) -> None:
        pattern = r"^docker\.io/rancher/k3s:v\d+\.\d+\.\d+-k3s\d+@sha256:[a-f0-9]{64}$"
        self.assertRegex(chart_install.K3S_IMAGE, pattern)

    def test_the_cluster_keeps_the_policy_controller_and_stays_on_the_loopback(self) -> None:
        command = chart_install.cluster_command("docker")
        self.assertIn("--privileged", command)
        self.assertIn("127.0.0.1::6443", command)
        disabled = [command[i + 1] for i, c in enumerate(command) if c == "--disable"]
        self.assertIn("traefik", disabled)
        self.assertNotIn("--disable-network-policy", command)

    def test_the_install_waits_for_jobs_rolls_back_and_turns_the_policy_on(self) -> None:
        command = chart_install.install_command("hosts-values.yaml")
        for flag in ("--wait", "--wait-for-jobs", "--rollback-on-failure"):
            self.assertIn(flag, command)
        self.assertIn("networkPolicyEnabled=true", command)
        source = next(c for c in command if c.startswith("networkPolicyIngressFrom="))
        self.assertIn(chart_install.CLIENT_NAMESPACE, source)

    def test_the_test_image_is_the_pin_of_values_yaml(self) -> None:
        self.assertRegex(chart_install.test_image(), r"^[^:@\s]+:[^@\s]+@sha256:[a-f0-9]{64}$")

    def test_the_namespaces_differ(self) -> None:
        names = {
            chart_install.CLIENT_NAMESPACE,
            chart_install.OTHER_NAMESPACE,
            chart_install.NAMESPACE,
        }
        self.assertEqual(len(names), 3)

    def test_the_client_pods_use_the_test_image(self) -> None:
        commands = chart_install.client_pod_commands("ns")
        self.assertTrue(any(chart_install.test_image() in c for c in commands))
        joined = [" ".join(c) for c in commands]
        account = next(i for i, c in enumerate(joined) if "serviceaccount/default" in c)
        run_pod = next(i for i, c in enumerate(joined) if " run client " in c)
        self.assertLess(account, run_pod)
        self.assertTrue(all("ns" in c for c in commands))


class Retry(unittest.TestCase):
    def test_a_command_with_output_passes(self) -> None:
        self.assertEqual(chart_install.retry(["echo", "node"], timeout=0).strip(), "node")

    def test_a_command_that_succeeds_without_output_does_not_pass(self) -> None:
        with self.assertRaises(RuntimeError):
            chart_install.retry(["true"], timeout=0)

    def test_a_failing_command_raises_after_the_timeout(self) -> None:
        with self.assertRaises(RuntimeError):
            chart_install.retry(["false"], timeout=0)


class Missing(unittest.TestCase):
    def test_an_answer_without_the_text_is_reported(self) -> None:
        expectation = chart_install.Expectation("docs", "/x", "https://example.com/x")
        self.assertEqual(len(chart_install.missing([expectation], {expectation: "nothing"})), 1)
        self.assertEqual(
            chart_install.missing([expectation], {expectation: "see https://example.com/x"}), []
        )
        self.assertEqual(len(chart_install.missing([expectation], {})), 1)


if __name__ == "__main__":
    unittest.main()
