"""A Newznab indexer with a fixed set of Releases, for the integration tests.

Sonarr and Radarr search it as they would a real indexer. Every search
answers with the same few Releases, named after what was searched for and
tagged with the IDs the App asked about, so the App matches them to the
Title it searched for. They differ in quality, size and age, and one is too
small for its quality, so the App rejects it. Each Release links to a small
NZB served here too, whose articles nntp-stub does not have, so a Grab
reaches SABnzbd and then fails there within seconds.
"""

import http.server
import time
import urllib.parse
from email.utils import formatdate
from xml.sax.saxutils import escape, quoteattr

GB = 1024**3

# (quality and source, size in bytes, age in hours). The last is far too
# small for a 1080p Release, so the Apps reject it.
RELEASES = [
    ("2160p.UHD.BluRay.x265", 58 * GB, 24 * 400),
    ("1080p.BluRay.x264", 12 * GB, 24 * 30),
    ("1080p.WEB-DL.DD5.1.H.264", 6 * GB, 5),
    ("720p.WEB-DL.DD5.1.H.264", 3 * GB, 24 * 2),
    ("1080p.WEB-DL.DD5.1.H.264.SAMPLE", 1024**2, 24 * 10),
]

CAPS = """<?xml version="1.0" encoding="UTF-8"?>
<caps>
  <server title="arr-cli newznab stub"/>
  <limits max="100" default="100"/>
  <searching>
    <search available="yes" supportedParams="q"/>
    <tv-search available="yes" supportedParams="q,season,ep,tvdbid"/>
    <movie-search available="yes" supportedParams="q,imdbid,tmdbid"/>
  </searching>
  <categories>
    <category id="2000" name="Movies"><subcat id="2040" name="HD"/></category>
    <category id="5000" name="TV"><subcat id="5040" name="HD"/></category>
  </categories>
</caps>
"""

NZB = """<?xml version="1.0" encoding="utf-8"?>
<!DOCTYPE nzb PUBLIC "-//newzBin//DTD NZB 1.1//EN" "http://www.newzbin.com/DTD/nzb/nzb-1.1.dtd">
<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">
 <file poster="arr-cli" date="1700000000" subject="&quot;{name}.part01.rar&quot; yEnc (1/1)">
  <groups><group>alt.binaries.test</group></groups>
  <segments><segment bytes="768000" number="1">{name}-1@arr-cli.test</segment></segments>
 </file>
</nzb>
"""


def releases(q):
    """The Releases for the search q, the query parameters, as RSS items."""
    t = q.get("t", "search")
    if t == "movie":
        base, category = "Stub.Movie.2000", "2040"
    elif t == "tvsearch":
        season, ep = q.get("season"), q.get("ep")
        base, category = "Stub.Series", "5040"
        if season and ep:
            base += ".S%02dE%02d" % (int(season), int(ep))
        elif season:
            base += ".S%02d" % int(season)
        else:
            base += ".S01E01"
    else:
        base, category = "Stub.Movie.2000", "2040"
    now = time.time()
    items = []
    for i, (quality, size, hours) in enumerate(RELEASES):
        name = "%s.%s-STUB" % (base, quality)
        guid = "stub-%s-%d" % (urllib.parse.quote(name), i)
        attrs = {"category": category, "size": str(size), "grabs": str(10 * i)}
        for key, attr in (("tvdbid", "tvdbid"), ("imdbid", "imdb"), ("tmdbid", "tmdbid")):
            if q.get(key):
                attrs[attr] = q[key].removeprefix("tt") if attr == "imdb" else q[key]
        link = "http://newznab-stub:8080/nzb/%s.nzb" % urllib.parse.quote(name)
        items.append(
            "<item><title>%s</title><guid isPermaLink=\"false\">%s</guid>"
            "<link>%s</link><pubDate>%s</pubDate><category>%s</category>"
            "<enclosure url=%s length=\"%d\" type=\"application/x-nzb\"/>%s</item>"
            % (
                escape(name),
                escape(guid),
                escape(link),
                formatdate(now - hours * 3600, usegmt=True),
                category,
                quoteattr(link),
                size,
                "".join(
                    "<newznab:attr name=%s value=%s/>" % (quoteattr(k), quoteattr(v))
                    for k, v in attrs.items()
                ),
            )
        )
    return items


def rss(items):
    return (
        '<?xml version="1.0" encoding="UTF-8"?>\n'
        '<rss version="2.0" xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/">'
        "<channel><title>arr-cli newznab stub</title>"
        '<newznab:response offset="0" total="%d"/>%s</channel></rss>\n'
        % (len(items), "".join(items))
    )


class Handler(http.server.BaseHTTPRequestHandler):
    def send(self, body, content_type):
        data = body.encode()
        self.send_response(200)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        url = urllib.parse.urlsplit(self.path)
        if url.path.startswith("/nzb/"):
            name = urllib.parse.unquote(url.path[len("/nzb/") :]).removesuffix(".nzb")
            self.send(NZB.format(name=escape(name)), "application/x-nzb")
            return
        q = dict(urllib.parse.parse_qsl(url.query))
        if q.get("t") == "caps":
            self.send(CAPS, "application/xml")
            return
        self.send(rss(releases(q)), "application/rss+xml")


if __name__ == "__main__":
    http.server.ThreadingHTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
