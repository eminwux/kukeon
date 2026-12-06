"""mkdocs hook: the landing page's footer links lead to pages of the built site.

overrides/home.html writes the footer's links itself. mkdocs checks the links
of Markdown pages only, so a page that moves leaves these links broken with no
warning (#1974). After the build, this reads the built home page and fails the
build when a footer link to this site has no file behind it.
"""

from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import urlsplit

from mkdocs.exceptions import PluginError


class _FooterLinks(HTMLParser):
    """Collects the href of every link inside a <footer>."""

    def __init__(self):
        super().__init__()
        self.depth = 0
        self.links = []

    def handle_starttag(self, tag, attrs):
        if tag == "footer":
            self.depth += 1
        elif tag == "a" and self.depth:
            href = dict(attrs).get("href")
            if href:
                self.links.append(href)

    def handle_endtag(self, tag):
        if tag == "footer" and self.depth:
            self.depth -= 1


def on_post_build(config, **kwargs):
    site = Path(config["site_dir"])
    parser = _FooterLinks()
    parser.feed((site / "index.html").read_text(encoding="utf-8"))

    # Links to this site are relative: no scheme, no host, and a path.
    local = [href for href in parser.links if not urlsplit(href).scheme and not urlsplit(href).netloc and urlsplit(href).path]
    if not local:
        raise PluginError("footer links: the built home page has no footer link to this site; has the footer of overrides/home.html changed?")

    missing = []
    for href in local:
        target = site / urlsplit(href).path
        if href.endswith("/") or target.is_dir():
            target = target / "index.html"
        if not target.is_file():
            missing.append(href)
    if missing:
        raise PluginError(f"footer links: overrides/home.html links to {', '.join(missing)}, which the built site doesn't have")
