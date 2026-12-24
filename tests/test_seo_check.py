# SPDX-License-Identifier: Apache-2.0
"""Tests of the search engine checks, on pages written for the test."""

import struct
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts"))

import seo_check  # noqa: E402

BASE = "https://example.com/docs"
URL = BASE + "/guides/x"


def page_html(**changes: str) -> str:
    parts = {
        "lang": "en-US",
        "title": "A page",
        "description": '<meta name="description" content="About the page">',
        "canonical": f'<link rel="canonical" href="{URL}">',
        "alternates": "".join(
            f'<link rel="alternate" hreflang="{code}" href="{BASE}/{code}/guides/x">'
            for code in ("en-US", "de-DE", "x-default")
        ),
        "og": "".join(
            f'<meta property="{key}" content="https://example.com/og.png">'
            for key in ("og:title", "og:description", "og:image", "og:url", "og:type")
        )
        + '<meta name="twitter:card" content="summary_large_image">',
        "body": "<h1>Page</h1>",
        **changes,
    }
    return (
        f'<html lang="{parts["lang"]}"><head><title>{parts["title"]}</title>{parts["description"]}'
        f"{parts['canonical']}{parts['alternates']}{parts['og']}</head><body>{parts['body']}</body></html>"
    )


def findings(**changes: str) -> list[str]:
    page = seo_check.parse_page(page_html(**changes))
    return seo_check.check_page(page, URL, "/docs", seo_check.LOCALES)


class CheckPage(unittest.TestCase):
    def test_a_complete_page_has_no_finding(self) -> None:
        self.assertEqual(findings(), [])

    def test_a_missing_title_is_found(self) -> None:
        self.assertIn("no title", findings(title=""))

    def test_a_missing_description_is_found(self) -> None:
        self.assertIn("no description", findings(description=""))

    def test_two_h1_are_found(self) -> None:
        self.assertIn("2 h1 elements, want 1", findings(body="<h1>A</h1><h1>B</h1>"))

    def test_a_canonical_link_to_another_page_is_found(self) -> None:
        other = '<link rel="canonical" href="https://example.com/other">'
        self.assertTrue(any("canonical link is" in item for item in findings(canonical=other)))

    def test_a_missing_alternate_is_found(self) -> None:
        only_english = '<link rel="alternate" hreflang="en-US" href="https://example.com/docs/x">'
        result = findings(alternates=only_english)
        self.assertIn("no alternate link for de-DE", result)
        self.assertIn("no alternate link for x-default", result)

    def test_an_alternate_outside_the_base_path_is_found(self) -> None:
        wrong = "".join(
            f'<link rel="alternate" hreflang="{code}" href="https://example.com/{code}">'
            for code in ("en-US", "de-DE", "x-default")
        )
        self.assertTrue(any("want it below" in item for item in findings(alternates=wrong)))

    def test_a_preview_picture_on_another_origin_is_found(self) -> None:
        other = (
            '<meta property="og:image" content="https://cdn.example.org/og.png">'
            '<meta property="og:title" content="t"><meta property="og:description" content="d">'
            '<meta property="og:url" content="u"><meta property="og:type" content="website">'
            '<meta name="twitter:card" content="summary">'
        )
        self.assertTrue(any("not on the origin" in item for item in findings(og=other)))

    def test_structured_data_must_be_json(self) -> None:
        bad = '<script type="application/ld+json">{nope</script>'
        self.assertIn("the structured data is no JSON", findings(body="<h1>x</h1>" + bad))


class Helpers(unittest.TestCase):
    def test_reads_the_addresses_of_a_sitemap(self) -> None:
        text = (
            "<urlset><url><loc>https://a/x</loc></url><url><loc> https://a/y </loc></url></urlset>"
        )
        self.assertEqual(seo_check.parse_sitemap(text), ["https://a/x", "https://a/y"])

    def test_reads_the_size_of_a_png(self) -> None:
        header = (
            b"\x89PNG\r\n\x1a\n" + struct.pack(">I", 13) + b"IHDR" + struct.pack(">II", 1200, 630)
        )
        self.assertEqual(seo_check.png_size(header), (1200, 630))
        self.assertIsNone(seo_check.png_size(b"GIF89a" + bytes(30)))

    def test_titles_and_descriptions_must_differ(self) -> None:
        result = seo_check.check_unique(
            "title", {"https://a/1": "Same", "https://a/2": "Same", "https://a/3": "Other"}
        )
        self.assertEqual(len(result), 1)
        self.assertIn("https://a/2", result[0])

    def test_the_language_of_an_address(self) -> None:
        self.assertEqual(seo_check.locale_of("https://a/docs/de-DE/x", "/docs"), "de-DE")
        self.assertEqual(seo_check.locale_of("https://a/docs/x", "/docs"), "en-US")


class CheckLanding(unittest.TestCase):
    """A landing page that passes, and one change for each finding."""

    root = "https://example.com"

    def setUp(self) -> None:
        self.files: dict[str, tuple[int, bytes]] = {}
        self.files[f"{self.root}/robots.txt"] = (
            200,
            f"User-agent: *\nAllow: /\n\nSitemap: {self.root}/sitemap.xml\n".encode(),
        )
        index = "".join(
            f"<sitemap><loc>{self.root}/sitemap-{code}.xml</loc></sitemap>"
            for code in seo_check.LOCALES
        )
        self.put("/sitemap.xml", f"<sitemapindex>{index}</sitemapindex>")
        for code in seo_check.LOCALES:
            links = "".join(
                f'<xhtml:link rel="alternate" hreflang="{other}" href="{self.address(other)}"/>'
                for other in ("en-US", "de-DE")
            )
            links += (
                f'<xhtml:link rel="alternate" hreflang="x-default" href="{self.address("en-US")}"/>'
            )
            self.put(
                f"/sitemap-{code}.xml",
                f"<urlset><url><loc>{self.address(code)}</loc>{links}</url></urlset>",
            )
            self.put(f"/{code}/", self.page(code))
            self.put(f"/{code}/index.html", self.page(code))
        self.put("/", '<html><head><meta name="robots" content="noindex, follow"></head></html>')
        png = b"\x89PNG\r\n\x1a\n" + struct.pack(">I", 13) + b"IHDR"
        self.files[f"{self.root}/og.png"] = (200, png + struct.pack(">II", 1200, 630))

    def address(self, code: str) -> str:
        return f"{self.root}/{code}/"

    def put(self, path: str, text: str) -> None:
        self.files[self.root + path] = (200, text.encode())

    def change(self, path: str, old: str, new: str) -> None:
        text = self.files[self.root + path][1].decode()
        self.assertIn(old, text)
        self.put(path, text.replace(old, new))

    def page(self, code: str) -> str:
        url = self.address(code)
        alternates = "".join(
            f'<link rel="alternate" hreflang="{other}" href="{self.address(target)}">'
            for other, target in (("en-US", "en-US"), ("de-DE", "de-DE"), ("x-default", "en-US"))
        )
        og = "".join(
            f'<meta property="{key}" content="{value}">'
            for key, value in (
                ("og:title", code),
                ("og:description", code),
                ("og:image", f"{self.root}/og.png"),
                ("og:url", url),
                ("og:type", "website"),
            )
        )
        return (
            f'<html lang="{code}"><head><title>Title {code}</title>'
            f'<meta name="description" content="About {code}">'
            f'<link rel="canonical" href="{url}">{alternates}{og}'
            '<meta name="twitter:card" content="summary_large_image"></head>'
            f'<body><h1>x</h1><a href="/{code}/">home</a><a href="#main">skip</a>'
            '<a href="mailto:a@example.com">mail</a><a href="https://docs.example.com">docs</a>'
            "</body></html>"
        )

    def get(self, url: str) -> tuple[int, dict[str, str], bytes]:
        status, body = self.files.get(url, (404, b""))
        kind = "image/png" if url.endswith(".png") else "text/html"
        return status, {"Content-Type": kind}, body

    def run_check(self, **options: object) -> str:
        files = [f"{code}/index.html" for code in seo_check.LOCALES]
        return "\n".join(seo_check.check_landing(self.root, "", files, get=self.get, **options))

    def test_a_complete_site_has_no_finding(self) -> None:
        self.assertEqual(self.run_check(), "")

    def test_a_missing_robots_file_and_its_lines_are_found(self) -> None:
        self.files[f"{self.root}/robots.txt"] = (404, b"Disallow: /")
        result = self.run_check()
        for finding in (
            "robots.txt answers 404",
            "no User-agent",
            "disallows the site",
            f"does not name {self.root}/sitemap.xml",
        ):
            self.assertIn(finding, result)

    def test_a_missing_sitemap_of_the_docs_is_found(self) -> None:
        result = self.run_check(extra_sitemaps=[f"{self.root}/docs/sitemap_index.xml"])
        self.assertIn("does not name https://example.com/docs/sitemap_index.xml", result)

    def test_a_missing_index_is_found(self) -> None:
        del self.files[f"{self.root}/sitemap.xml"]
        self.assertIn(
            "the sitemap index https://example.com/sitemap.xml answers 404", self.run_check()
        )

    def test_one_sitemap_for_all_languages_is_found(self) -> None:
        self.put("/sitemap.xml", f"<urlset><url><loc>{self.address('en-US')}</loc></url></urlset>")
        self.assertIn("want one sitemap for each", self.run_check())

    def test_a_missing_and_an_empty_sitemap_are_found(self) -> None:
        del self.files[f"{self.root}/sitemap-en-US.xml"]
        self.put("/sitemap-de-DE.xml", "<urlset></urlset>")
        result = self.run_check()
        self.assertIn("sitemap-en-US.xml answers 404", result)
        self.assertIn("sitemap-de-DE.xml lists no page", result)

    def test_a_page_of_another_language_in_a_sitemap_is_found(self) -> None:
        self.change(
            "/sitemap-de-DE.xml", f"<loc>{self.address('de-DE')}", f"<loc>{self.address('en-US')}"
        )
        result = self.run_check()
        self.assertIn("lists a page of another language", result)
        self.assertIn("is listed twice", result)

    def test_a_redirect_of_a_listed_address_is_found(self) -> None:
        self.files[self.address("de-DE")] = (301, b"")
        self.assertIn(f"{self.address('de-DE')} answers 301", self.run_check())

    def test_a_canonical_link_without_the_slash_is_found(self) -> None:
        self.change(
            "/en-US/", f'canonical" href="{self.root}/en-US/', f'canonical" href="{self.root}/en-US'
        )
        self.assertIn("not exactly the listed address", self.run_check())

    def test_another_og_url_is_found(self) -> None:
        self.change("/en-US/", f'og:url" content="{self.root}/en-US/', 'og:url" content="x')
        self.assertIn("og:url is x", self.run_check())

    def test_other_alternates_than_the_sitemap_has_are_found(self) -> None:
        self.change(
            "/en-US/",
            f'hreflang="de-DE" href="{self.root}/de-DE/',
            f'hreflang="de-DE" href="{self.root}/de-DE',
        )
        self.assertIn("differ from those in the sitemap", self.run_check())

    def test_shared_titles_and_descriptions_are_found(self) -> None:
        self.change("/de-DE/", "Title de-DE", "Title en-US")
        self.change("/de-DE/", "About de-DE", "About en-US")
        result = self.run_check()
        self.assertIn("the title 'Title en-US'", result)
        self.assertIn("the description 'About en-US'", result)

    def test_a_placeholder_noindex_and_a_wrong_language_are_found(self) -> None:
        self.change("/de-DE/", "<h1>x</h1>", "<h1>__ss_docs_url__</h1>")
        self.change("/de-DE/", "<title>", '<meta name="robots" content="noindex"><title>')
        self.change("/de-DE/", 'lang="de-DE"', 'lang="en-US"')
        result = self.run_check()
        self.assertIn("holds a placeholder", result)
        self.assertIn("says noindex", result)
        self.assertIn("lang is en-US, want de-DE", result)

    def test_a_preview_picture_of_another_size_is_found(self) -> None:
        status, data = self.files[f"{self.root}/og.png"]
        self.files[f"{self.root}/og.png"] = (status, data[:16] + struct.pack(">II", 600, 315))
        self.assertIn("is 600x315, want 1200x630", self.run_check())

    def test_a_root_page_that_is_indexed_is_found(self) -> None:
        self.put("/", "<html></html>")
        self.assertIn("the root page is not noindex", self.run_check())

    def test_a_missing_root_page_is_found(self) -> None:
        del self.files[f"{self.root}/"]
        self.assertIn("the root page answers 404", self.run_check())

    def test_a_broken_internal_link_is_found(self) -> None:
        self.change("/en-US/index.html", 'href="/en-US/"', 'href="/en-US/nothing"')
        self.assertIn("the link /en-US/nothing answers 404", self.run_check())

    def test_a_missing_html_file_is_found(self) -> None:
        del self.files[f"{self.root}/en-US/index.html"]
        self.assertIn("en-US/index.html answers 404", self.run_check())

    def test_the_page_of_an_unknown_address_answers_404(self) -> None:
        self.files[f"{self.root}/404.html"] = (404, b'<a href="/en-US/">home</a>')
        result = seo_check.check_landing(self.root, "", ["404.html"], get=self.get)
        self.assertEqual(result, [])

    def test_a_link_out_of_the_base_path_is_found(self) -> None:
        page = seo_check.parse_page('<a href="/other">x</a><a href="/docs/x">docs</a>')
        result = seo_check.check_links(
            "https://a/site/en-US/", page, "https://a/site", ["https://a/docs"], {}, self.get
        )
        self.assertEqual(result, ["https://a/site/en-US/: the link /other leaves the site"])


class CheckSite(unittest.TestCase):
    def serve(self, files: dict[str, tuple[int, bytes]]) -> seo_check.Fetch:
        def get(url: str) -> tuple[int, dict[str, str], bytes]:
            status, body = files.get(url, (404, b""))
            return (
                status,
                {"Content-Type": "image/png" if url.endswith(".png") else "text/html"},
                body,
            )

        return get

    def test_a_site_whose_robots_names_no_sitemap_fails(self) -> None:
        get = self.serve({"https://a/robots.txt": (200, b"User-agent: *\n")})
        result = seo_check.check_site("s", "https://a", "", "/sitemap.xml", get=get)
        self.assertTrue(any("does not name" in item for item in result))

    def test_a_listed_page_that_answers_404_fails(self) -> None:
        get = self.serve(
            {
                "https://a/robots.txt": (200, b"Sitemap: https://a/sitemap.xml\n"),
                "https://a/sitemap.xml": (
                    200,
                    b"<urlset><url><loc>https://a/en-US</loc></url></urlset>",
                ),
            }
        )
        result = seo_check.check_site("s", "https://a", "", "/sitemap.xml", get=get)
        self.assertIn("s: https://a/en-US answers 404", result)

    def test_a_missing_extra_sitemap_in_robots_fails(self) -> None:
        get = self.serve(
            {
                "https://a/robots.txt": (200, b"Sitemap: https://a/sitemap.xml\n"),
                "https://a/sitemap.xml": (200, b"<urlset></urlset>"),
            }
        )
        result = seo_check.check_site(
            "s", "https://a", "", "/sitemap.xml", ["https://a/docs/sitemap_index.xml"], get=get
        )
        self.assertTrue(any("robots.txt does not name https://a/docs" in item for item in result))


if __name__ == "__main__":
    unittest.main()
