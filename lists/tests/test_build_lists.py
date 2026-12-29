"""Tests for the NullRoute DNS blocklist aggregator."""

from __future__ import annotations

import hashlib
import importlib.util
import json
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

LISTS_DIR = Path(__file__).resolve().parent.parent
SPEC = importlib.util.spec_from_file_location("build_lists", LISTS_DIR / "build_lists.py")
assert SPEC and SPEC.loader
bl = importlib.util.module_from_spec(SPEC)
sys.modules["build_lists"] = bl
SPEC.loader.exec_module(bl)


class NormalizeDomainTests(unittest.TestCase):
    def test_accepts_and_canonicalizes(self):
        cases = {
            "Example.COM": "example.com",
            "  ad.doubleclick.net.  ": "ad.doubleclick.net",
            "*.Tracking.Example.com": "tracking.example.com",
            "||ads.example.com^": "ads.example.com",
            "_dmarc.example.com": "_dmarc.example.com",
            "münchen.de": "xn--mnchen-3ya.de",
        }
        for raw, want in cases.items():
            with self.subTest(raw=raw):
                self.assertEqual(bl.normalize_domain(raw), want)

    def test_rejects_unusable_entries(self):
        for raw in [
            "", "localhost", "localhost.localdomain", "broadcasthost", "ip6-localhost",
            "127.0.0.1", "0.0.0.0", "1.2.3.4", "::1", "example", "foo.local",
            "bad domain.com", "-bad.com", "bad-.com", "a..b.com", "exa$mple.com",
            "http://example.com", "example.com/path", "*.", "example.123",
            "a" * 64 + ".com", "toolong." + ".".join(["a" * 62, "b" * 62, "c" * 62, "d" * 62]),
            "home.arpa", "router.lan",
        ]:
            with self.subTest(raw=raw):
                self.assertIsNone(bl.normalize_domain(raw))


class ParserTests(unittest.TestCase):
    def test_parse_hosts(self):
        text = """
        # comment
        0.0.0.0 ad.doubleclick.net
        127.0.0.1 localhost localhost.localdomain
        0.0.0.0 a.example.com b.example.com # trailing
        ::1 ip6-localhost ip6-loopback
        0.0.0.0
        not-an-ip foo.example.com
        0.0.0.0 0.0.0.0
        """
        got = bl.extract_domains({"source_type": "hosts"}, text)
        self.assertEqual(got, ["a.example.com", "ad.doubleclick.net", "b.example.com"])

    def test_parse_domains(self):
        text = """
        # comment
        ! adblock comment
        Example.com
        *.wild.example.org
        ||ad.example.net^
        inline.example.com # trailing comment
        0.0.0.0 hosts-style-line.example.com
        [Adblock Plus 2.0]
        """
        got = bl.extract_domains({"source_type": "domains"}, text)
        self.assertEqual(got, ["ad.example.net", "example.com", "inline.example.com", "wild.example.org"])

    def test_parse_adblock_keeps_only_whole_domain_rules(self):
        text = """
        ! comment
        [Adblock Plus 2.0]
        ||ads.example.com^
        ||tracker.example.net^$third-party
        @@||allowed.example.com^
        example.org##.banner
        ||example.org/path^
        /regex-ad/
        ||banner.example.io^
        """
        got = bl.extract_domains({"source_type": "adblock"}, text)
        self.assertEqual(got, ["ads.example.com", "banner.example.io"])

    def test_duplicates_are_removed_and_sorted(self):
        text = "b.example.com\na.example.com\nb.example.com\nA.EXAMPLE.COM\n"
        got = bl.extract_domains({"source_type": "domains"}, text)
        self.assertEqual(got, ["a.example.com", "b.example.com"])


class SeedBuildTests(unittest.TestCase):
    def setUp(self):
        self.sources = bl.load_sources(LISTS_DIR / "sources.json")

    def test_catalog_is_valid(self):
        self.assertEqual(len(self.sources), 16)
        ids = [s["id"] for s in self.sources]
        self.assertEqual(len(ids), len(set(ids)))
        defaults = [s["id"] for s in self.sources if s.get("default")]
        self.assertEqual(defaults, ["oisd-big", "hagezi-tif"])
        categories = {s["category"] for s in self.sources}
        self.assertTrue({"ads", "privacy", "malware", "adult", "gambling", "social"} <= categories)
        for seed_id in ("adult", "gambling", "social"):
            listed = [s for s in self.sources if s["category"] == seed_id]
            self.assertTrue(listed, f"no list for module category {seed_id}")

    def test_seed_build_writes_valid_manifest(self):
        with tempfile.TemporaryDirectory() as tmp:
            dist = Path(tmp) / "dist"
            failures, _ = bl.build(self.sources, dist, seed_dir=LISTS_DIR / "seed")
            self.assertEqual(failures, 0)
            manifest = json.loads((dist / "manifest.json").read_text())
            self.assertEqual(manifest["version"], 1)
            self.assertTrue(manifest["updated_at"].endswith("Z"))
            self.assertEqual([e["id"] for e in manifest["lists"]], [s["id"] for s in self.sources])
            for entry in manifest["lists"]:
                path = dist / entry["file"]
                self.assertTrue(path.is_file(), f"missing file for {entry['id']}")
                raw = path.read_bytes()
                lines = raw.decode().splitlines()
                self.assertEqual(lines, sorted(set(lines)), f"{entry['id']} not sorted/unique")
                self.assertEqual(len(lines), entry["domains"])
                self.assertEqual(hashlib.sha256(raw).hexdigest(), entry["sha256"])
                self.assertEqual(entry["file"], f"{entry['id']}.domains")
            by_id = {e["id"]: e for e in manifest["lists"]}
            self.assertGreater(by_id["oisd-big"]["domains"], 10)
            self.assertGreater(by_id["hagezi-tif"]["domains"], 0)
            self.assertTrue(by_id["oisd-big"].get("default"))
            self.assertNotIn("default", by_id["hagezi-pro"])
            self.assertIn("ad.doubleclick.net", (dist / "oisd-big.domains").read_text().splitlines())
            self.assertNotIn("localhost", (dist / "stevenblack-unified.domains").read_text().splitlines())
            # Hosts-format seed must be stripped down to domains.
            self.assertIn("ad.doubleclick.net", (dist / "stevenblack-unified.domains").read_text().splitlines())
            # Adblock seed must drop exceptions/options/cosmetic rules.
            easy = (dist / "easylist.domains").read_text().splitlines()
            self.assertEqual(easy, ["ad.doubleclick.net", "ads.twitter.com", "adservice.google.com",
                                    "googleads.g.doubleclick.net", "pagead2.googlesyndication.com"])

    def test_failed_source_keeps_previous_data(self):
        with tempfile.TemporaryDirectory() as tmp:
            dist = Path(tmp) / "dist"
            bl.build(self.sources, dist, seed_dir=LISTS_DIR / "seed")
            before = json.loads((dist / "manifest.json").read_text())
            before_domains = (dist / "oisd-big.domains").read_text()
            with mock.patch.object(bl, "fetch", side_effect=RuntimeError("network down")):
                failures, messages = bl.build(self.sources, dist, only={"oisd-big"})
            self.assertEqual(failures, 1)
            self.assertTrue(any("kept" in m for m in messages))
            after = json.loads((dist / "manifest.json").read_text())
            self.assertEqual((dist / "oisd-big.domains").read_text(), before_domains)
            by_id_before = {e["id"]: e for e in before["lists"]}
            by_id_after = {e["id"]: e for e in after["lists"]}
            self.assertEqual(by_id_after["oisd-big"]["domains"], by_id_before["oisd-big"]["domains"])
            # Other lists stay intact and the manifest still lists every list.
            self.assertEqual(len(after["lists"]), len(self.sources))
            self.assertEqual(by_id_after["hagezi-tif"], by_id_before["hagezi-tif"])

    def test_only_build_refreshes_subset_and_keeps_rest(self):
        with tempfile.TemporaryDirectory() as tmp:
            dist = Path(tmp) / "dist"
            bl.build(self.sources, dist, seed_dir=LISTS_DIR / "seed")
            with mock.patch.object(bl, "fetch", return_value="||fresh.example.com^\n"):
                failures, _ = bl.build(self.sources, dist, only={"oisd-small"})
            self.assertEqual(failures, 0)
            by_id = {e["id"]: e for e in json.loads((dist / "manifest.json").read_text())["lists"]}
            self.assertEqual((dist / "oisd-small.domains").read_text(), "fresh.example.com\n")
            self.assertEqual(by_id["oisd-small"]["domains"], 1)
            self.assertIn("ad.doubleclick.net", (dist / "oisd-big.domains").read_text())

    def test_unknown_only_id_raises(self):
        with tempfile.TemporaryDirectory() as tmp:
            with self.assertRaises(ValueError):
                bl.build(self.sources, Path(tmp) / "dist", seed_dir=LISTS_DIR / "seed", only={"nope"})

    def test_invalid_catalog_is_rejected(self):
        bad = Path(tempfile.mkdtemp()) / "sources.json"
        bad.write_text(json.dumps({"lists": [{"id": "Bad ID", "name": "x"}]}))
        with self.assertRaises(ValueError):
            bl.load_sources(bad)


if __name__ == "__main__":
    unittest.main()
