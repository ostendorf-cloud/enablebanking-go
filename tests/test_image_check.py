# SPDX-License-Identifier: Apache-2.0
"""Tests of the findings of the image check. They run without a container engine."""

import subprocess
import sys
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts"))

import image_check  # noqa: E402 - after the path above

LABELS = dict.fromkeys(image_check.REQUIRED_LABELS, "x")
GOOD_CONFIG: dict[str, object] = {
    "User": "65532:65532",
    "Entrypoint": ["/static-server"],
    "Labels": LABELS,
}
HOST_CONFIG: dict[str, object] = {
    "ReadonlyRootfs": True,
    "SecurityOpt": ["no-new-privileges"],
    "NetworkMode": "none",
}
GOOD_CONTAINER: dict[str, object] = {
    "HostConfig": HOST_CONFIG,
    "EffectiveCaps": None,
    "BoundingCaps": None,
}
GOOD_HEADERS = {
    "Content-Security-Policy": "default-src 'self'; object-src 'none'; frame-ancestors 'none'",
    "X-Content-Type-Options": "nosniff",
    "Referrer-Policy": "same-origin",
    "Cross-Origin-Opener-Policy": "same-origin",
}


class ImageFindings(unittest.TestCase):
    def test_a_good_image_has_none(self) -> None:
        self.assertEqual(image_check.image_findings(GOOD_CONFIG), [])

    def test_root_is_found(self) -> None:
        findings = image_check.image_findings({**GOOD_CONFIG, "User": ""})
        self.assertEqual(len(findings), 1)
        self.assertIn("runs as", findings[0])

    def test_a_shell_entrypoint_is_found(self) -> None:
        findings = image_check.image_findings({**GOOD_CONFIG, "Entrypoint": ["/bin/sh"]})
        self.assertIn("entrypoint", findings[0])

    def test_a_missing_label_is_found(self) -> None:
        labels = dict(LABELS)
        del labels["org.opencontainers.image.licenses"]
        findings = image_check.image_findings({**GOOD_CONFIG, "Labels": labels})
        self.assertEqual(findings, ["the label org.opencontainers.image.licenses is missing"])

    def test_labels_that_are_no_object_are_found(self) -> None:
        findings = image_check.image_findings({**GOOD_CONFIG, "Labels": ["a"]})
        self.assertEqual(findings, ["Labels is not an object"])

    def test_a_config_that_is_no_object_is_found(self) -> None:
        self.assertEqual(image_check.config_findings({}), ["Config is not an object"])
        self.assertEqual(image_check.config_findings({"Config": GOOD_CONFIG}), [])


class ContainerFindings(unittest.TestCase):
    def test_a_hardened_container_has_none(self) -> None:
        self.assertEqual(image_check.container_findings(GOOD_CONTAINER, True), [])

    def test_a_writable_file_system_is_found(self) -> None:
        host = {**HOST_CONFIG, "ReadonlyRootfs": False}
        findings = image_check.container_findings({**GOOD_CONTAINER, "HostConfig": host}, True)
        self.assertEqual(findings, ["the root file system is writable"])

    def test_capabilities_are_found(self) -> None:
        findings = image_check.container_findings(
            {**GOOD_CONTAINER, "BoundingCaps": ["CAP_KILL"]}, True
        )
        self.assertEqual(findings, ["the container holds capabilities"])

    def test_privilege_gain_is_found(self) -> None:
        host = {**HOST_CONFIG, "SecurityOpt": []}
        findings = image_check.container_findings({**GOOD_CONTAINER, "HostConfig": host}, True)
        self.assertEqual(findings, ["the container may gain privileges"])

    def test_the_network_counts_only_for_an_isolated_run(self) -> None:
        host = {**HOST_CONFIG, "NetworkMode": "bridge"}
        container = {**GOOD_CONTAINER, "HostConfig": host}
        self.assertEqual(len(image_check.container_findings(container, True)), 1)
        self.assertEqual(image_check.container_findings(container, False), [])

    def test_a_host_config_that_is_no_object_is_found(self) -> None:
        findings = image_check.container_findings({**GOOD_CONTAINER, "HostConfig": None}, True)
        self.assertEqual(findings, ["HostConfig is not an object"])

    def test_a_state_that_is_no_object_or_missing_is_found(self) -> None:
        answers: tuple[dict[str, object], ...] = ({"State": None}, {})
        for answer in answers:
            with (
                self.subTest(answer),
                mock.patch.object(image_check, "run"),
                mock.patch.object(image_check, "inspect_json", return_value=answer),
            ):
                findings = image_check.stop_and_check_exit("podman", "c")
                self.assertEqual(findings, ["c: State is not an object"])


class Inspect(unittest.TestCase):
    def test_an_answer_without_an_object_raises_with_the_command(self) -> None:
        for answer in ("{}", "[]", "[1]"):
            done = subprocess.CompletedProcess([], 0, answer, "")
            with (
                self.subTest(answer),
                mock.patch.object(image_check, "run", return_value=done),
                self.assertRaisesRegex(RuntimeError, "podman image inspect img"),
            ):
                image_check.inspect_json("podman", "image", "img")


class HeaderFindings(unittest.TestCase):
    def test_good_headers_have_none(self) -> None:
        self.assertEqual(image_check.header_findings(GOOD_HEADERS), [])

    def test_header_names_are_case_insensitive(self) -> None:
        lowered = {key.lower(): value for key, value in GOOD_HEADERS.items()}
        self.assertEqual(image_check.header_findings(lowered), [])

    def test_unsafe_code_is_found(self) -> None:
        headers = {
            **GOOD_HEADERS,
            "Content-Security-Policy": GOOD_HEADERS["Content-Security-Policy"]
            + "; script-src 'unsafe-inline'",
        }
        self.assertEqual(image_check.header_findings(headers), ["the policy allows unsafe code"])

    def test_webassembly_is_no_unsafe_code(self) -> None:
        policy = GOOD_HEADERS["Content-Security-Policy"] + "; script-src 'self' 'wasm-unsafe-eval'"
        headers = {**GOOD_HEADERS, "Content-Security-Policy": policy}
        self.assertEqual(image_check.header_findings(headers), [])

    def test_a_missing_header_is_found(self) -> None:
        headers = {
            key: value for key, value in GOOD_HEADERS.items() if key != "X-Content-Type-Options"
        }
        self.assertEqual(len(image_check.header_findings(headers)), 1)


class Commands(unittest.TestCase):
    def test_the_hardened_run_has_every_flag(self) -> None:
        command = image_check.hardened_run_command("podman", "c", "i", {"A": "1"}, False)
        for flag in (
            "--read-only",
            "--cap-drop=ALL",
            "--security-opt=no-new-privileges",
            "--network=none",
        ):
            self.assertIn(flag, command)
        self.assertEqual(command[-1], "i")
        self.assertIn("A=1", command)

    def test_a_published_run_has_a_network_and_a_loopback_port(self) -> None:
        command = image_check.hardened_run_command("podman", "c", "i", {}, True)
        self.assertNotIn("--network=none", command)
        self.assertIn("127.0.0.1::3000", command)

    def test_a_site_image_is_built_from_the_root_on_the_base_of_its_containerfile(self) -> None:
        command = image_check.build_site_command("podman", "docs", "img")
        self.assertEqual(command[-1], ".")
        self.assertNotIn("--build-arg", command)
        self.assertIn("build/docs/Containerfile", command)
        self.assertIn(
            "build/landing/Containerfile",
            image_check.build_site_command("podman", "landing", "img"),
        )

    def test_every_image_has_a_page_a_prefix_and_settings(self) -> None:
        for name in image_check.SITE_IMAGES:
            self.assertIn(name, image_check.PAGES)
            self.assertIn(name, image_check.PREFIXES)
            self.assertIn(name, image_check.EXAMPLE_ENV)
            self.assertTrue(image_check.PAGES[name].startswith(image_check.PREFIXES[name] or "/"))


class Links(unittest.TestCase):
    def test_the_docs_link_of_the_landing_page_is_looked_for(self) -> None:
        page = '<a href="https://docs.example.com">docs</a>'
        self.assertEqual(image_check.link_findings("landing", page), [])
        self.assertEqual(
            image_check.link_findings("landing", "<html>"),
            ["landing: the start page does not link https://docs.example.com"],
        )
        self.assertEqual(image_check.link_findings("docs", "<html>"), [])


class Assets(unittest.TestCase):
    page = (
        '<link rel="icon" type="image/svg+xml" href="/docs/favicon.svg">'
        '<script src="/docs/_nuxt/a.js">'
    )

    def test_the_paths_of_the_favicon_and_a_nuxt_asset_are_read(self) -> None:
        self.assertEqual(
            image_check.asset_paths(self.page),
            {"favicon": "/docs/favicon.svg", "_nuxt asset": "/docs/_nuxt/a.js"},
        )

    def test_a_favicon_outside_the_base_path_is_found(self) -> None:
        page = self.page.replace('href="/docs/favicon.svg"', 'href="/favicon.svg"')
        with mock.patch.object(image_check, "fetch", return_value=(200, {}, "")):
            findings = image_check.asset_findings("docs", page, "/docs", "http://127.0.0.1:1")
        self.assertEqual(len(findings), 1)
        self.assertIn("favicon /favicon.svg is not served below /docs", findings[0])

    def test_a_page_without_assets_is_found(self) -> None:
        findings = image_check.asset_findings("docs", "<html>", "/docs", "http://127.0.0.1:1")
        self.assertEqual(len(findings), 2)


if __name__ == "__main__":
    unittest.main()
