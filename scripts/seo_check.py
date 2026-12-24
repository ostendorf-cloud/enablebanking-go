# SPDX-License-Identifier: Apache-2.0
"""Search engine checks of the landing page and the documentation, against the file server.

The two sites are built as the images build them (placeholders in the files). This script starts
the pinned `static-server` from the PATH for each site with the settings of a layout and reads what
it answers:

- one origin with paths: the landing page at the root and the documentation at /docs, behind a
  small front server that sends /docs to the documentation, as an ingress does;
- every site at its own origin.

Every page that a sitemap lists must answer 200 and have one h1, a title of its own, a
description, one absolute canonical link that names the page, alternate links for every language
and x-default, Open Graph and Twitter card data, and no placeholder. The picture of the link
preview must exist at 1200 by 630 pixels on the origin of the page. robots.txt must name the
sitemaps.

The landing page is held to more: its sitemap index names one sitemap for each language, a listed
address answers without a redirect and is exactly the canonical link and og:url, descriptions are
unique, the alternate links of a page are those of its sitemap, the root page is noindex and every
internal link of every HTML file leads to a file of the site. The documentation may redirect to
the address with a slash, because the duxt layer writes its addresses.

Usage:
    python scripts/seo_check.py
"""

from __future__ import annotations

import json
import os
import re
import signal
import socket
import struct
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from collections.abc import Callable, Mapping, Sequence
from dataclasses import dataclass, field
from html.parser import HTMLParser
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urljoin, urlsplit

ROOT = Path(__file__).resolve().parent.parent
BINARY = "static-server"
LOCALES = ("en-US", "de-DE")
DEFAULT_LOCALE = "en-US"
MARKER = "__ss_"
OG_SIZE = (1200, 630)


@dataclass
class Page:
    """What a search engine reads from the head and the body of a page."""

    lang: str = ""
    title: str = ""
    h1: int = 0
    meta: dict[str, str] = field(default_factory=dict)
    canonicals: list[str] = field(default_factory=list)
    alternates: dict[str, str] = field(default_factory=dict)
    jsonld: list[str] = field(default_factory=list)
    links: list[str] = field(default_factory=list)


class _Reader(HTMLParser):
    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.page = Page()
        self._in_title = False
        self._in_jsonld = False
        self._buffer = ""

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        a = {key: value or "" for key, value in attrs}
        link = a.get("href") if tag in ("a", "link") else a.get("src")
        if link and tag in ("a", "link", "script", "img"):
            self.page.links.append(link)
        if tag == "html":
            self.page.lang = a.get("lang", "")
        elif tag == "title":
            self._in_title = True
        elif tag == "h1":
            self.page.h1 += 1
        elif tag == "meta":
            key = a.get("name") or a.get("property")
            if key:
                self.page.meta[key] = a.get("content", "")
        elif tag == "link":
            rel = a.get("rel", "").split()
            if "canonical" in rel:
                self.page.canonicals.append(a.get("href", ""))
            if "alternate" in rel and a.get("hreflang"):
                self.page.alternates[a["hreflang"]] = a.get("href", "")
        elif tag == "script" and a.get("type") == "application/ld+json":
            self._in_jsonld = True
            self._buffer = ""

    def handle_endtag(self, tag: str) -> None:
        if tag == "title":
            self._in_title = False
        elif tag == "script" and self._in_jsonld:
            self._in_jsonld = False
            self.page.jsonld.append(self._buffer)

    def handle_data(self, data: str) -> None:
        if self._in_title:
            self.page.title += data
        elif self._in_jsonld:
            self._buffer += data


def parse_page(text: str) -> Page:
    reader = _Reader()
    reader.feed(text)
    reader.close()
    return reader.page


def parse_sitemap(text: str) -> list[str]:
    """The addresses of a sitemap or of a sitemap index, in order."""
    return re.findall(r"<loc>\s*([^<\s]+)\s*</loc>", text)


def parse_alternates(text: str) -> dict[str, dict[str, str]]:
    """The alternate links of every page of a sitemap: address to language to address."""
    result: dict[str, dict[str, str]] = {}
    for block in re.findall(r"<url>(.*?)</url>", text, re.S):
        locs = parse_sitemap(block)
        if locs:
            links = re.findall(r'hreflang="([^"]+)"\s+href="([^"]+)"', block)
            result[locs[0]] = dict(links)
    return result


def png_size(data: bytes) -> tuple[int, int] | None:
    """The width and height of a PNG file, or None when the bytes are no PNG."""
    if len(data) < 24 or data[:8] != b"\x89PNG\r\n\x1a\n":
        return None
    width, height = struct.unpack(">II", data[16:24])
    return width, height


def locale_of(url: str, base: str) -> str:
    """The language of a page address: the first segment below the base path."""
    path = urlsplit(url).path
    rest = path[len(base) :] if path.startswith(base) else path
    first = rest.strip("/").split("/")[0]
    return first if first in LOCALES else DEFAULT_LOCALE


def check_page(page: Page, url: str, base: str, locales: Sequence[str]) -> list[str]:
    """Findings for one indexable page."""
    findings = []
    origin = "{0.scheme}://{0.netloc}".format(urlsplit(url))
    if not page.title.strip():
        findings.append("no title")
    if not page.meta.get("description", "").strip():
        findings.append("no description")
    if page.h1 != 1:
        findings.append(f"{page.h1} h1 elements, want 1")
    if len(page.canonicals) != 1:
        findings.append(f"{len(page.canonicals)} canonical links, want 1")
    elif page.canonicals[0].rstrip("/") != url.rstrip("/"):
        findings.append(f"the canonical link is {page.canonicals[0]}, want {url}")
    if not page.lang:
        findings.append("the html element has no lang")
    for want in [*locales, "x-default"]:
        href = page.alternates.get(want)
        if not href:
            findings.append(f"no alternate link for {want}")
        elif not href.startswith(origin + base):
            findings.append(
                f"the alternate link for {want} is {href}, want it below {origin}{base}"
            )
    for key in ("og:title", "og:description", "og:image", "og:url", "og:type", "twitter:card"):
        if not page.meta.get(key):
            findings.append(f"no {key}")
    image = page.meta.get("og:image", "")
    if image and not image.startswith(origin):
        findings.append(f"og:image is not on the origin of the page: {image}")
    for block in page.jsonld:
        try:
            json.loads(block)
        except json.JSONDecodeError:
            findings.append("the structured data is no JSON")
    return findings


def check_unique(what: str, values: Mapping[str, str]) -> list[str]:
    """Findings for pages that share a title or a description."""
    seen: dict[str, str] = {}
    findings = []
    for url, value in sorted(values.items()):
        key = value.strip()
        if key in seen:
            findings.append(f"{url}: the {what} {key!r} is the {what} of {seen[key]} too")
        seen.setdefault(key, url)
    return findings


Fetch = Callable[[str], tuple[int, dict[str, str], bytes]]


def fetch(url: str) -> tuple[int, dict[str, str], bytes]:
    request = urllib.request.Request(url, headers={"Accept-Encoding": "identity"})  # noqa: S310
    try:
        with urllib.request.urlopen(request, timeout=10) as response:  # noqa: S310
            return response.status, dict(response.headers), response.read()
    except urllib.error.HTTPError as error:
        return error.code, dict(error.headers), error.read()


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args: object, **kwargs: object) -> None:
        return None


def fetch_once(url: str) -> tuple[int, dict[str, str], bytes]:
    """Like `fetch`, but a redirect is the answer and is not followed."""
    opener = urllib.request.build_opener(_NoRedirect)
    request = urllib.request.Request(url, headers={"Accept-Encoding": "identity"})  # noqa: S310
    try:
        with opener.open(request, timeout=10) as response:
            return response.status, dict(response.headers), response.read()
    except urllib.error.HTTPError as error:
        return error.code, dict(error.headers), error.read()


def check_picture(url: str, image: str, get: Fetch) -> list[str]:
    """Findings for the picture of the link preview of a page."""
    status, headers, data = get(image)
    if status != 200 or not headers.get("Content-Type", "").startswith("image/"):
        return [f"{url}: the preview picture {image} answers {status}"]
    size = png_size(data)
    if size != OG_SIZE:
        found = "no PNG" if size is None else f"{size[0]}x{size[1]}"
        return [f"{url}: the preview picture is {found}, want {OG_SIZE[0]}x{OG_SIZE[1]}"]
    return []


def check_links(
    url: str, page: Page, root: str, foreign: Sequence[str], seen: dict[str, int], get: Fetch
) -> list[str]:
    """Findings for the internal links of an HTML file.

    A link below an address in `foreign` belongs to another site on the same origin.
    """
    origin = "{0.scheme}://{0.netloc}".format(urlsplit(root))
    findings = []
    for link in page.links:
        target = urljoin(url, link).split("#")[0]
        if not target.startswith(origin + "/"):
            continue
        if any(target == other or target.startswith(other + "/") for other in foreign):
            continue
        if not target.startswith(root + "/"):
            findings.append(f"{url}: the link {link} leaves the site")
            continue
        if target not in seen:
            seen[target] = get(target)[0]
        if seen[target] != 200:
            findings.append(f"{url}: the link {link} answers {seen[target]}")
    return findings


def check_landing(
    origin: str,
    base: str,
    html_files: Sequence[str],
    foreign: Sequence[str] = (),
    extra_sitemaps: Sequence[str] = (),
    get: Fetch = fetch_once,
) -> list[str]:
    """Checks the landing page. `get` does not follow redirects.

    `html_files` are the paths of the HTML files of the build below the site.
    """
    root = origin + base
    findings: list[str] = []
    status, _, robots = get(root + "/robots.txt")
    lines = [line.strip() for line in robots.decode("utf-8", "replace").splitlines()]
    if status != 200:
        findings.append(f"robots.txt answers {status}")
    if "User-agent: *" not in lines:
        findings.append("robots.txt has no User-agent: *")
    if "Disallow: /" in lines:
        findings.append("robots.txt disallows the site")
    index_url = root + "/sitemap.xml"
    named = [line.split(":", 1)[1].strip() for line in lines if line.startswith("Sitemap:")]
    findings += [
        f"robots.txt does not name {url}"
        for url in (index_url, *extra_sitemaps)
        if url not in named
    ]

    status, _, body = get(index_url)
    if status != 200:
        return [*findings, f"the sitemap index {index_url} answers {status}"]
    text = body.decode("utf-8", "replace")
    sitemaps = parse_sitemap(text)
    wanted = [f"{root}/sitemap-{locale}.xml" for locale in LOCALES]
    if "<sitemapindex" not in text or sorted(sitemaps) != sorted(wanted):
        findings.append(
            f"the sitemap index names {sitemaps}, want one sitemap for each of {wanted}"
        )
    listed: dict[str, dict[str, str]] = {}
    for locale, sitemap in zip(LOCALES, wanted, strict=True):
        status, _, sub = get(sitemap)
        if status != 200:
            findings.append(f"the sitemap {sitemap} answers {status}")
            continue
        entries = parse_alternates(sub.decode("utf-8", "replace"))
        if not entries:
            findings.append(f"the sitemap {sitemap} lists no page")
        for url, alternates in entries.items():
            if locale_of(url, base) != locale:
                findings.append(f"the sitemap {sitemap} lists a page of another language: {url}")
            if url in listed:
                findings.append(f"{url} is listed twice")
            listed[url] = alternates

    titles: dict[str, str] = {}
    descriptions: dict[str, str] = {}
    for url, alternates in listed.items():
        status, headers, content = get(url)
        if status != 200:
            findings.append(f"{url} answers {status}")
            continue
        html = content.decode("utf-8", "replace")
        page = parse_page(html)
        titles[url] = page.title
        descriptions[url] = page.meta.get("description", "")
        findings += [f"{url}: {f}" for f in check_page(page, url, base, LOCALES)]
        if MARKER in html:
            findings.append(f"{url}: the page holds a placeholder")
        if "noindex" in headers.get("X-Robots-Tag", "") or "noindex" in page.meta.get("robots", ""):
            findings.append(f"{url}: an indexable page says noindex")
        if page.lang != locale_of(url, base):
            findings.append(f"{url}: lang is {page.lang}, want {locale_of(url, base)}")
        if page.canonicals and page.canonicals[0] != url:
            findings.append(f"{url}: the canonical link is not exactly the listed address")
        if page.meta.get("og:url") != url:
            findings.append(f"{url}: og:url is {page.meta.get('og:url')}, want {url}")
        if page.alternates != alternates:
            findings.append(f"{url}: the alternate links differ from those in the sitemap")
        if page.meta.get("og:image"):
            findings += check_picture(url, page.meta["og:image"], get)
    findings += check_unique("title", titles)
    findings += check_unique("description", descriptions)

    status, _, content = get(root + "/")
    if status != 200:
        findings.append(f"the root page answers {status}")
    elif "noindex" not in parse_page(content.decode("utf-8", "replace")).meta.get("robots", ""):
        findings.append("the root page is not noindex")

    seen: dict[str, int] = {}
    for name in html_files:
        url = f"{root}/{name}"
        status, _, content = get(url)
        # The file server sends the page of an unknown address with the status 404.
        if status != (404 if name == "404.html" else 200):
            findings.append(f"{url} answers {status}")
            continue
        page = parse_page(content.decode("utf-8", "replace"))
        findings += check_links(url, page, root, foreign, seen, get)
    return [f"landing: {finding}" for finding in findings]


def check_site(
    name: str,
    origin: str,
    base: str,
    sitemap: str,
    extra_sitemaps: Sequence[str] = (),
    get: Fetch = fetch,
) -> list[str]:
    """Reads the sitemap of a site and checks every page it lists, and robots.txt.

    `sitemap` is the path of the sitemap of this site below its base path. robots.txt must name it,
    and must name every address in `extra_sitemaps` too.
    """
    prefix = f"{name}: "
    findings: list[str] = []
    root = origin + base
    status, _, robots = get(root + "/robots.txt")
    robots_text = robots.decode("utf-8", "replace")
    if status != 200:
        findings.append(f"{prefix}robots.txt answers {status}")
    named = [
        line.split(":", 1)[1].strip()
        for line in robots_text.splitlines()
        if line.lower().startswith("sitemap:")
    ]
    index_url = root + sitemap
    if index_url not in named:
        findings.append(f"{prefix}robots.txt does not name {index_url}: {robots_text!r}")
        return findings
    findings += [
        f"{prefix}robots.txt does not name {url}" for url in extra_sitemaps if url not in named
    ]
    status, _, body = get(index_url)
    if status != 200:
        return [*findings, f"{prefix}the sitemap {index_url} answers {status}"]
    pages: list[str] = []
    for loc in parse_sitemap(body.decode()):
        if loc.endswith(".xml"):
            status, _, sub = get(loc)
            if status != 200:
                findings.append(f"{prefix}the sitemap {loc} answers {status}")
                continue
            pages += parse_sitemap(sub.decode())
        else:
            pages.append(loc)
    if not pages:
        findings.append(f"{prefix}the sitemap lists no page")
    titles: dict[str, str] = {}
    for url in pages:
        if MARKER in url:
            findings.append(f"{prefix}{url}: the sitemap holds a placeholder")
            continue
        status, headers, content = get(url)
        text = content.decode("utf-8", "replace")
        if status != 200:
            findings.append(f"{prefix}{url} answers {status}")
            continue
        if MARKER in text:
            findings.append(f"{prefix}{url}: the page holds a placeholder")
        if (
            "noindex" in headers.get("X-Robots-Tag", "")
            or "noindex" in text.lower().split("<body")[0]
        ):
            findings.append(f"{prefix}{url}: an indexable page says noindex")
        page = parse_page(text)
        titles[url] = page.title
        findings += [f"{prefix}{url}: {f}" for f in check_page(page, url, base, LOCALES)]
        if page.lang != locale_of(url, base):
            findings.append(f"{prefix}{url}: lang is {page.lang}, want {locale_of(url, base)}")
    findings += [f"{prefix}{f}" for f in check_unique("title", titles)]
    # The picture of the link preview of the first page.
    if pages:
        first = parse_page(get(pages[0])[2].decode("utf-8", "replace"))
        image = first.meta.get("og:image", "")
        if image:
            findings += [f"{prefix}{f}" for f in check_picture(pages[0], image, get)]
    return findings


def free_port() -> int:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return int(sock.getsockname()[1])


def start_site(
    name: str, port: int, public_url: str, variables: Mapping[str, str]
) -> subprocess.Popen[bytes]:
    env = {
        **os.environ,
        "STATIC_SERVER_DIR": str(ROOT / "apps" / name / ".output" / "public"),
        "STATIC_SERVER_MANIFEST": str(ROOT / "build" / name / "static-server.yaml"),
        "STATIC_SERVER_LISTEN_ADDR": f"127.0.0.1:{port}",
        "STATIC_SERVER_PUBLIC_URL": public_url,
        "STATIC_SERVER_LOG_LEVEL": "warn",
        **{f"STATIC_SERVER_VAR_{key.upper()}": value for key, value in variables.items()},
    }
    process = subprocess.Popen([BINARY, "serve"], env=env, stdout=subprocess.DEVNULL)  # noqa: S603
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline:
        try:
            if fetch(f"http://127.0.0.1:{port}/healthz")[0] == 200:
                return process
        except OSError:
            time.sleep(0.1)
    process.kill()
    raise RuntimeError(f"{name} did not start")


def front_server(port: int, routes: Mapping[str, int]) -> ThreadingHTTPServer:
    """Sends a path prefix to a backend, like an ingress. The longest prefix wins."""

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self) -> None:  # noqa: N802
            prefix = max((p for p in routes if self.path.startswith(p)), key=len)
            url = f"http://127.0.0.1:{routes[prefix]}{self.path}"
            status, headers, body = fetch_once(url)
            self.send_response(status)
            for key, value in headers.items():
                if key.lower() not in {"transfer-encoding", "connection", "content-length"}:
                    self.send_header(key, value)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, format: str, *args: object) -> None:  # noqa: A002
            return

    server = ThreadingHTTPServer(("127.0.0.1", port), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server


def html_files(public: Path) -> list[str]:
    """The HTML files of a build, as paths below the site."""
    return sorted(path.relative_to(public).as_posix() for path in public.rglob("*.html"))


def run_layout(layout: str) -> list[str]:
    processes: list[subprocess.Popen[bytes]] = []
    server: ThreadingHTTPServer | None = None
    try:
        landing_port, docs_port = free_port(), free_port()
        if layout == "one origin":
            front = free_port()
            origin = f"http://127.0.0.1:{front}"
            landing = (origin, "")
            docs = (origin, "/docs")
            server = front_server(front, {"": landing_port, "/docs": docs_port})
        else:
            landing = (f"http://127.0.0.1:{landing_port}", "")
            docs = (f"http://127.0.0.1:{docs_port}", "")
        docs_url = docs[0] + docs[1]
        processes.append(
            start_site("landing", landing_port, landing[0] + landing[1], {"docs_url": docs_url})
        )
        processes.append(start_site("docs", docs_port, docs_url, {}))
        # When the docs share the host, the landing page names their sitemap in its robots.txt: a
        # robots.txt counts only at the root of a host.
        shared = [docs_url + "/sitemap_index.xml"] if layout == "one origin" else []
        files = html_files(ROOT / "apps" / "landing" / ".output" / "public")
        foreign = [docs_url] if layout == "one origin" else []
        findings = check_landing(landing[0], landing[1], files, foreign, shared)
        findings += check_site("docs", docs[0], docs[1], "/sitemap_index.xml")
        return [f"{layout}: {finding}" for finding in findings]
    finally:
        if server:
            server.shutdown()
        for process in processes:
            process.send_signal(signal.SIGTERM)
            process.wait(timeout=20)


def main(argv: Sequence[str]) -> int:
    if len(argv) != 1:
        print("usage: seo_check.py", file=sys.stderr)
        return 2
    findings: list[str] = []
    for layout in ("one origin", "own origins"):
        findings += run_layout(layout)
    for finding in findings:
        print(f"seo: {finding}", file=sys.stderr)
    print("seo:", "failed" if findings else "ok")
    return 1 if findings else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
