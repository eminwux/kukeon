"""mkdocs hook: what search engines and AI assistants read besides the pages.

AI assistants answer from pages they can fetch and quote (#1994). This hook
derives everything they read from the docs themselves, so none of it can
drift from what the pages say:

- every page in `nav` must have a `description:` in its front matter, the
  page's <meta name="description"> and its line in llms.txt; the build fails
  on a page without one;
- `llms.txt` (https://llmstxt.org): the site summary and one line per page,
  that page's description, grouped in sections;
- `llms-full.txt`: the key pages (KEY_PAGES) as plain Markdown, with links
  made absolute and Material's tabs and admonitions unfolded;
- JSON-LD for overrides/main.html: SoftwareApplication on the home page,
  BreadcrumbList on every other page, and FAQPage on a page whose front
  matter sets `faq: true`, built from its question headings (an h2 or h3
  ending in "?") and the text that follows each one.
"""

import re
from html.parser import HTMLParser
from pathlib import Path
from posixpath import normpath

from mkdocs.exceptions import PluginError
from mkdocs.structure.pages import Page

# llms.txt sections, in order. A nav page goes in the first section whose
# prefix its source path starts with; every other nav page goes in Optional,
# which llmstxt.org reserves for links a reader can skip.
SECTIONS = [
    ("Getting started", ("getting-started.md", "web-ui/", "install/", "guides/first-agent.md", "vision.md")),
    ("Use cases", ("use-cases/",)),
    ("Concepts", ("concepts/",)),
    ("CLI", ("cli/",)),
    ("FAQ", ("faq.md",)),
]

# The pages llms-full.txt holds, in this order: what Kukeon is, how to start,
# the questions people ask, and the commands those answers use.
KEY_PAGES = [
    "getting-started.md",
    "use-cases/multiple-terminals.md",
    "use-cases/parallel-ai-agents.md",
    "use-cases/persistent-terminals.md",
    "use-cases/share-a-terminal.md",
    "use-cases/isolated-terminal-per-project.md",
    "use-cases/kukeon-vs-tmux-screen-zellij-dev-containers.md",
    "faq.md",
    "vision.md",
    "web-ui/index.md",
    "guides/first-agent.md",
    "concepts/overview.md",
    "concepts/cell.md",
    "install/prerequisites.md",
    "cli/kuke-run.md",
    "cli/kuke-attach.md",
    "cli/kuke-write.md",
    "cli/kuke-screenshot.md",
]

# What every page of llms.txt and llms-full.txt can't leave out. The same
# limits are in docs/site/vision.md#what-ships-today.
LIMITS = (
    "Kukeon is Linux only (amd64 and arm64, with cgroup v2, containerd and iptables); "
    "there is no macOS or Windows version. It is pre-v1, so manifests, CLI commands and "
    "daemon behavior can still change between minor releases. The web UI has one admin "
    "login and no per-user accounts. Install: `curl -fsSL https://kukeon.io/install.sh | bash`."
)

_nav_pages: list[Page] = []
_markdown: dict[str, str] = {}
_files = None


def _abs(config, url: str) -> str:
    url = url.lstrip("/")
    if url.startswith("./"):
        url = url[2:]  # the home page's url is "./"
    return config["site_url"].rstrip("/") + "/" + url


def on_nav(nav, config, files):
    global _files
    _files = files
    _nav_pages[:] = [p for p in nav.pages if p.file.generated_by is None]
    _markdown.clear()


def on_page_markdown(markdown, page, config, files):
    _markdown[page.file.src_uri] = markdown
    return markdown


# ---------------------------------------------------------------- JSON-LD


class _Questions(HTMLParser):
    """Collects (question, answer) pairs from a page's HTML.

    A question is an h2 or h3 whose text ends in "?"; its answer is the text
    up to the next h1, h2 or h3. The permalink after each heading is skipped.
    """

    def __init__(self):
        super().__init__()
        self.pairs = []
        self.heading = None  # text of the heading being read
        self.answer = None  # text of the current question's answer
        self.skip = 0

    def handle_starttag(self, tag, attrs):
        if tag in ("h1", "h2", "h3"):
            self._close()
            self.heading = []
        elif self.skip or (tag == "a" and "headerlink" in (dict(attrs).get("class") or "")):
            self.skip += 1
        elif tag in ("p", "li", "pre", "tr", "br") and self.answer is not None:
            self.answer.append(" ")

    def handle_endtag(self, tag):
        if tag in ("h1", "h2", "h3") and self.heading is not None:
            text = _squash("".join(self.heading))
            self.heading = None
            if tag != "h1" and text.endswith("?"):
                self.pairs.append([text, None])
                self.answer = []
        elif self.skip and tag == "a":
            self.skip -= 1

    def handle_data(self, data):
        if self.skip:
            return
        if self.heading is not None:
            self.heading.append(data)
        elif self.answer is not None:
            self.answer.append(data)

    def _close(self):
        if self.answer is not None:
            self.pairs[-1][1] = _squash("".join(self.answer))
        self.answer = None

    def close(self):
        super().close()
        self._close()


def _squash(text: str) -> str:
    return re.sub(r"\s+", " ", text).strip()


def _faq(page, html):
    parser = _Questions()
    parser.feed(html)
    parser.close()
    pairs = [(q, a) for q, a in parser.pairs if a]
    if not pairs:
        raise PluginError(f"agent discovery: {page.file.src_uri} sets `faq: true` but has no question heading with an answer")
    return {
        "@context": "https://schema.org",
        "@type": "FAQPage",
        "mainEntity": [
            {"@type": "Question", "name": q, "acceptedAnswer": {"@type": "Answer", "text": a}} for q, a in pairs
        ],
    }


def _first_page(item):
    while item is not None and not getattr(item, "is_page", False):
        children = getattr(item, "children", None)
        item = children[0] if children else None
    return item


def _breadcrumbs(page, config):
    trail = [("Home", _abs(config, ""))]
    for section in reversed(page.ancestors):
        first = _first_page(section)
        if first is not None and first is not page:
            trail.append((section.title, _abs(config, first.url)))
    trail.append((page.title, _abs(config, page.url)))
    return {
        "@context": "https://schema.org",
        "@type": "BreadcrumbList",
        "itemListElement": [
            {"@type": "ListItem", "position": i, "name": name, "item": url}
            for i, (name, url) in enumerate(trail, start=1)
        ],
    }


def _software(page, config):
    repo = config["repo_url"].rstrip("/")
    return {
        "@context": "https://schema.org",
        "@type": ["SoftwareApplication", "SoftwareSourceCode"],
        "name": "Kukeon",
        "description": page.meta["description"],
        "url": _abs(config, ""),
        "applicationCategory": "DeveloperApplication",
        "operatingSystem": "Linux",
        "offers": {"@type": "Offer", "price": "0", "priceCurrency": "USD"},
        "license": "https://www.apache.org/licenses/LICENSE-2.0",
        "codeRepository": repo,
        "downloadUrl": repo + "/releases",
        "installUrl": _abs(config, "install.sh"),
        "screenshot": _abs(config, "assets/screenshots/workbench.png"),
        "programmingLanguage": "Go",
    }


def on_page_content(html, page, config, files):
    docs = []
    if page.is_homepage:
        docs.append(_software(page, config))
    else:
        docs.append(_breadcrumbs(page, config))
    if page.meta.get("faq"):
        docs.append(_faq(page, html))
    page.meta["jsonld"] = docs
    return html


# ---------------------------------------------------------------- llms.txt

_LINK = re.compile(r"(!?\[[^\]]*\]\()([^)\s]+)((?:\s+\"[^\"]*\")?\))")
_ATTRS = re.compile(r"\{\s*[.#:\w][^{}\n]*\}")
_BLOCK = re.compile(r'^(\s*)(===|!!!|\?\?\?\+?)\s*([\w-]*)\s*(?:"([^"]*)")?\s*$')
_FENCE = re.compile(r"^\s*(`{3,}|~{3,})")
# A code span: a run of backticks, up to the next run of the same length,
# not across a blank line.
_CODE_SPAN = re.compile(r"(`+)(?!`)(?:(?!\n[ \t]*\n).)*?(?<!`)\1(?!`)", re.S)


def _in_prose(markdown, fn):
    """Applies fn to the Markdown outside fenced code blocks and code spans.

    Code must reach llms-full.txt as the page shows it: to _ATTRS,
    `${CELL_IP}`, awk's `{print $4}` and `/run/kukeon/{a,b}` look like
    attribute lists, and a link in code is not a link.
    """

    def prose(text):
        # Each code span becomes a placeholder while fn runs, so a link
        # whose text is code, [`kuke attach`](cli/kuke-attach.md), stays
        # one link.
        spans = []

        def hide(m):
            spans.append(m.group(0))
            return f"\0{len(spans) - 1}\0"

        text = fn(_CODE_SPAN.sub(hide, text))
        return re.sub(r"\0(\d+)\0", lambda m: spans[int(m.group(1))], text)

    out, lines, fence = [], [], None
    for line in markdown.split("\n"):
        if fence is not None:
            out.append(line)
            if re.fullmatch(r"\s*" + re.escape(fence[0]) + "{%d,}\\s*" % len(fence), line):
                fence = None
            continue
        m = _FENCE.match(line)
        if m:
            if lines:
                out.append(prose("\n".join(lines)))
                lines = []
            fence = m.group(1)
            out.append(line)
        else:
            lines.append(line)
    if lines:
        out.append(prose("\n".join(lines)))
    return "\n".join(out)


def _absolute_links(markdown, page, config, files):
    def repl(m):
        target = m.group(2)
        if re.match(r"^[a-z][a-z0-9+.-]*:|^#|^/", target):
            return m.group(0)
        path, _, anchor = target.partition("#")
        src = normpath(str(Path(page.file.src_uri).parent / path)).lstrip("./") if path else page.file.src_uri
        file = files.get_file_from_path(src)
        url = file.url if file is not None else src
        return m.group(1) + _abs(config, url) + ("#" + anchor if anchor else "") + m.group(3)

    return _LINK.sub(repl, markdown)


def _unfold(markdown):
    """Turns Material's tabs and admonitions into plain Markdown.

    `=== "CLI"` and `!!! note "Title"` introduce a block indented by four
    spaces, which plain Markdown would read as code. Each becomes a bold
    label and its body is dedented.
    """
    out, depth = [], []
    for line in markdown.split("\n"):
        while depth and line.strip() and not line.startswith(" " * depth[-1]):
            depth.pop()
        indent = depth[-1] if depth else 0
        body = line[indent:] if line.startswith(" " * indent) else line.lstrip()
        m = _BLOCK.match(body)
        if m:
            kind, title = m.group(3), m.group(4)
            label = title if title is not None else (kind.capitalize() if m.group(2) != "===" else "")
            if label:
                out.append(f"**{label}**")
            depth.append(indent + len(m.group(1)) + 4)
            continue
        out.append(body)
    return "\n".join(out)


def _clean(markdown, page, config, files):
    markdown = _in_prose(markdown, lambda text: _ATTRS.sub("", _absolute_links(text, page, config, files)))
    markdown = re.sub(r'^<a id="[^"]*"></a>\n', "", markdown, flags=re.M)
    markdown = _unfold(markdown)
    return re.sub(r"\n{3,}", "\n\n", markdown).strip() + "\n"


def _section(page):
    src = page.file.src_uri
    for title, prefixes in SECTIONS:
        if src.startswith(prefixes):
            return title
    return "Optional"


def on_post_build(config, **kwargs):
    missing = [p.file.src_uri for p in _nav_pages if not p.meta.get("description")]
    if missing:
        raise PluginError("agent discovery: these nav pages have no `description:` in their front matter: " + ", ".join(missing))

    site = Path(config["site_dir"])
    summary = config["site_description"]

    groups = {title: [] for title, _ in SECTIONS}
    groups["Optional"] = []
    for page in _nav_pages:
        if page.is_homepage:
            continue
        groups[_section(page)].append(f"- [{page.title}]({_abs(config, page.url)}): {page.meta['description']}")

    lines = ["# Kukeon", "", f"> {summary}", "", LIMITS, ""]
    for title, links in groups.items():
        if links:
            lines += [f"## {title}", "", *links, ""]
    (site / "llms.txt").write_text("\n".join(lines), encoding="utf-8")

    by_src = {p.file.src_uri: p for p in _nav_pages}
    full = ["# Kukeon", "", f"> {summary}", "", LIMITS, ""]
    for src in KEY_PAGES:
        page = by_src.get(src)
        if page is None or src not in _markdown:
            raise PluginError(f"agent discovery: KEY_PAGES lists {src}, which is not a page in nav")
        full += ["---", "", f"Source: {_abs(config, page.url)}", "", _clean(_markdown[src], page, config, _files)]
    (site / "llms-full.txt").write_text("\n".join(full), encoding="utf-8")
