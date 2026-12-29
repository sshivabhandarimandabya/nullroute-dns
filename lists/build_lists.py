#!/usr/bin/env python3
"""NullRoute DNS blocklist aggregator.

Downloads every source in sources.json, normalizes and deduplicates domains,
and writes one sorted domain file per list plus manifest.json. The Go server
reads manifest.json and the .domains files directly (see server/internal/lists).

Usage:
    python3 lists/build_lists.py                  # fetch all sources and build
    python3 lists/build_lists.py --seed           # build from lists/seed (no network)
    python3 lists/build_lists.py --only oisd-big  # refresh a subset
    python3 lists/build_lists.py --allow-partial  # exit 0 even if a source failed

The build is safe to run while the server is live: domain files are written
first, then manifest.json is replaced atomically. The server notices the new
manifest (poll or SIGHUP), hot-swaps the catalog, and bumps rules_version for
every profile so clients flush their caches.
"""

from __future__ import annotations

import argparse
import concurrent.futures
import hashlib
import ipaddress
import json
import os
import re
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parent
DEFAULT_SOURCES = ROOT / "sources.json"
DEFAULT_DIST = ROOT / "dist"
DEFAULT_SEED_DIR = ROOT / "seed"
USER_AGENT = "NullRouteDNS-list-builder/1.0 (+https://github.com/your-org/nullroutedns)"

ID_RE = re.compile(r"^[a-z0-9][a-z0-9-]{0,63}$")
LABEL_RE = re.compile(r"^[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$")
ADBLOCK_DOMAIN_RE = re.compile(r"^\|\|([a-z0-9._-]+)\^$", re.IGNORECASE)

# Hostnames that appear in hosts files or resolver bootstrap data and must never
# become blocking entries.
SKIP_DOMAINS = {
    "localhost", "localhost.localdomain", "local", "broadcasthost", "localdomain",
    "ip6-localhost", "ip6-loopback", "ip6-localnet", "ip6-mcastprefix",
    "ip6-allnodes", "ip6-allrouters", "ip6-allhosts", "loopback",
    "default.mitmproxy.hub", "mitmproxy.hub", "router", "router.lan", "gateway",
    "localhost.localnet", "home", "home.arpa",
}
SKIP_TLDS = {"localhost", "local", "localdomain", "arpa", "lan", "internal", "invalid"}
VALID_SOURCE_TYPES = ("hosts", "domains", "wildcard", "adblock")
VALID_CATEGORIES = {
    "ads", "privacy", "malware", "adult", "gambling", "social", "fakenews",
    "annoyance", "cryptomining", "other",
}
VALID_AUDIENCES = {"general", "advanced"}


# ── Normalization ───────────────────────────────────────────────────────────

def normalize_domain(raw: str) -> str | None:
    """Return a canonical lowercase domain, or None when raw is not usable."""
    if not raw:
        return None
    d = raw.strip().lower()
    if not d or d.startswith(("#", "!", "[", "/", "@@")):
        return None
    for prefix in ("||", "*.", "."):
        if d.startswith(prefix):
            d = d[len(prefix):]
    if d.endswith("^"):
        d = d[:-1]
    d = d.rstrip(".")
    if not d or len(d) > 253:
        return None
    if any(c in d for c in " \t\r\n/\\?#@:[]^|$*!\"'=,;()"):
        return None
    if not d.isascii():
        try:
            d = d.encode("idna").decode("ascii").lower()
        except (UnicodeError, ValueError):
            return None
    if d in SKIP_DOMAINS or "." not in d:
        return None
    labels = d.split(".")
    tld = labels[-1]
    if tld in SKIP_TLDS or not re.search(r"[a-z]", tld):
        return None
    # Reject bare IPv4 literals such as 1.2.3.4 (TTL digits only in last label).
    if tld.isdigit():
        return None
    try:
        ipaddress.ip_address(d)
        return None
    except ValueError:
        pass
    for label in labels:
        if not LABEL_RE.match(label):
            return None
    return d


# ── Source parsers (each yields raw domain candidates) ──────────────────────

def parse_hosts(text: str):
    """Parse a hosts file: lines of `<ip> <host> [<host> ...]`."""
    for line in text.splitlines():
        line = line.split("#", 1)[0].strip()
        if not line:
            continue
        parts = line.split()
        if len(parts) < 2:
            continue
        try:
            ipaddress.ip_address(parts[0])
        except ValueError:
            continue
        for host in parts[1:]:
            yield host


def parse_domains(text: str):
    """Parse one-domain-per-line lists (OISD, HaGeZi, Firebog, Anti-AD)."""
    for line in text.splitlines():
        s = line.strip()
        if not s or s[0] in "#![/":
            continue
        if "#" in s:
            s = s.split("#", 1)[0].strip()
        if not s:
            continue
        if " " in s or "\t" in s:
            # Proxylists or adblock-style compound lines are not domain entries.
            token = s.split()[0]
            if not token.startswith("||") and token.endswith("^"):
                continue
            s = token
        yield s


def parse_adblock(text: str):
    """Parse adblock filter syntax, keeping only whole-domain rules.

    Only `||example.com^` rules are usable at the DNS layer: options ($...),
    paths, exceptions (@@), element hiding (##), and cosmetic rules are skipped
    because applying them as full-domain blocks would over-block.
    """
    for line in text.splitlines():
        s = line.strip()
        if not s or s[0] in "![" or s.startswith("@@") or "#" in s:
            continue
        m = ADBLOCK_DOMAIN_RE.match(s)
        if m:
            yield m.group(1)


PARSERS = {
    "hosts": parse_hosts,
    "domains": parse_domains,
    "wildcard": parse_domains,
    "adblock": parse_adblock,
}


def extract_domains(source: dict, text: str) -> list[str]:
    parser = PARSERS[source["source_type"]]
    domains: set[str] = set()
    for raw in parser(text):
        d = normalize_domain(raw)
        if d:
            domains.add(d)
    return sorted(domains)


# ── Fetching ────────────────────────────────────────────────────────────────

def fetch(url: str, timeout: float, retries: int = 2) -> str:
    last_error: Exception | None = None
    req = urllib.request.Request(url, headers={
        "User-Agent": USER_AGENT,
        "Accept": "text/plain,*/*;q=0.8",
    })
    for attempt in range(retries + 1):
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                status = getattr(resp, "status", 200)
                if status != 200:
                    raise RuntimeError(f"HTTP {status}")
                data = resp.read()
            if not data:
                raise RuntimeError("empty response body")
            return data.decode("utf-8", errors="replace")
        except (urllib.error.URLError, TimeoutError, OSError, RuntimeError) as exc:
            last_error = exc
            if attempt < retries:
                time.sleep(1.5 * (attempt + 1))
    raise RuntimeError(str(last_error) if last_error else "download failed")


# ── Catalog validation ──────────────────────────────────────────────────────

def load_sources(path: Path) -> list[dict]:
    data = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(data, list) and isinstance(data, dict):
        data = data.get("lists")
    if not isinstance(data, list) or not data:
        raise ValueError(f"{path}: expected a non-empty 'lists' array")
    seen: set[str] = set()
    errors: list[str] = []
    for i, src in enumerate(data):
        where = f"list[{i}] ({src.get('id', '?')})"
        for key in ("id", "name", "description", "category", "audience", "source_type", "url", "project_url"):
            if not isinstance(src.get(key), str) or not src[key].strip():
                errors.append(f"{where}: missing {key}")
        if not ID_RE.match(str(src.get("id", ""))):
            errors.append(f"{where}: invalid id")
        if src.get("id") in seen:
            errors.append(f"{where}: duplicate id")
        seen.add(src.get("id"))
        if src.get("source_type") not in VALID_SOURCE_TYPES:
            errors.append(f"{where}: invalid source_type {src.get('source_type')!r}")
        if src.get("category") not in VALID_CATEGORIES:
            errors.append(f"{where}: invalid category {src.get('category')!r}")
        if src.get("audience") not in VALID_AUDIENCES:
            errors.append(f"{where}: invalid audience {src.get('audience')!r}")
        url = str(src.get("url", ""))
        if not url.startswith(("https://", "http://")):
            errors.append(f"{where}: url must be http(s)")
    if errors:
        raise ValueError("invalid sources.json:\n  " + "\n  ".join(errors))
    return data


def manifest_entry(src: dict, domains_count: int, sha256: str) -> dict:
    entry = {
        "id": src["id"],
        "name": src["name"],
        "description": src["description"],
        "category": src["category"],
        "audience": src["audience"],
        "source_type": src["source_type"],
        "project_url": src["project_url"],
    }
    if src.get("license"):
        entry["license"] = src["license"]
    if src.get("warning"):
        entry["warning"] = src["warning"]
    if src.get("default"):
        entry["default"] = True
    entry["file"] = f"{src['id']}.domains"
    entry["domains"] = domains_count
    entry["sha256"] = sha256
    return entry


def write_atomic(path: Path, data: bytes) -> None:
    tmp = path.with_name(path.name + ".tmp")
    tmp.write_bytes(data)
    os.replace(tmp, path)


def read_previous_manifest(path: Path) -> dict:
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
        if isinstance(data, dict) and isinstance(data.get("lists"), list):
            return {e["id"]: e for e in data["lists"] if isinstance(e, dict) and "id" in e}
    except (OSError, ValueError):
        pass
    return {}


# ── Build ───────────────────────────────────────────────────────────────────

def build(
    sources: list[dict],
    dist: Path,
    seed_dir: Path | None = None,
    only: set[str] | None = None,
    timeout: float = 45.0,
    workers: int = 6,
) -> tuple[int, list[str]]:
    """Build domain files and manifest.json. Returns (failure_count, messages)."""
    dist.mkdir(parents=True, exist_ok=True)
    previous = read_previous_manifest(dist / "manifest.json")
    messages: list[str] = []
    failures = 0

    unknown = (only or set()) - {s["id"] for s in sources}
    if unknown:
        raise ValueError(f"unknown list id(s) in --only: {', '.join(sorted(unknown))}")

    selected = [s for s in sources if only is None or s["id"] in only]

    # Fetch (or read seed) outside the per-list processing loop so downloads run
    # in parallel and a slow source cannot delay the others.
    texts: dict[str, str] = {}
    errors: dict[str, str] = {}
    if seed_dir is not None:
        for src in selected:
            seed_name = src.get("seed") or f"{src['id']}.txt"
            seed_path = seed_dir / seed_name
            if seed_path.is_file():
                texts[src["id"]] = seed_path.read_text(encoding="utf-8", errors="replace")
            else:
                texts[src["id"]] = ""
    else:
        with concurrent.futures.ThreadPoolExecutor(max_workers=max(1, workers)) as pool:
            futures = {pool.submit(fetch, src["url"], timeout): src for src in selected}
            for fut in concurrent.futures.as_completed(futures):
                src = futures[fut]
                try:
                    texts[src["id"]] = fut.result()
                except Exception as exc:  # noqa: BLE001 - reported per source
                    errors[src["id"]] = str(exc)

    entries: list[dict] = []
    for src in sources:
        lid = src["id"]
        file_name = f"{lid}.domains"
        file_path = dist / file_name
        prev = previous.get(lid)
        is_selected = only is None or lid in only

        if is_selected and lid in texts:
            domains = extract_domains(src, texts[lid])
            body = ("\n".join(domains) + "\n") if domains else ""
            raw = body.encode("utf-8")
            write_atomic(file_path, raw)
            entries.append(manifest_entry(src, len(domains), hashlib.sha256(raw).hexdigest()))
            mode = "seed" if seed_dir is not None else "fetched"
            messages.append(f"  {lid:<24} {len(domains):>8} domains  ({mode})")
        elif is_selected and lid in errors:
            failures += 1
            # Keep the last good file and metadata instead of wiping a list.
            if prev and file_path.is_file():
                entry = manifest_entry(src, int(prev.get("domains", 0)), str(prev.get("sha256", "")))
                entries.append(entry)
                messages.append(f"  {lid:<24} FAILED: {errors[lid]} (kept {entry['domains']} previous domains)")
            else:
                raw = b""
                write_atomic(file_path, raw)
                entries.append(manifest_entry(src, 0, hashlib.sha256(raw).hexdigest()))
                messages.append(f"  {lid:<24} FAILED: {errors[lid]} (no previous data; wrote empty list)")
        else:
            # Not refreshed in this run: preserve previous metadata/file if valid.
            if prev and file_path.is_file():
                body = file_path.read_bytes()
                count = body.count(b"\n") if body else 0
                entries.append(manifest_entry(src, count, hashlib.sha256(body).hexdigest()))
                messages.append(f"  {lid:<24} {count:>8} domains  (kept)")
            else:
                raw = b""
                write_atomic(file_path, raw)
                entries.append(manifest_entry(src, 0, hashlib.sha256(raw).hexdigest()))
                messages.append(f"  {lid:<24} {0:>8} domains  (empty)")

    manifest = {
        "version": 1,
        "updated_at": datetime.now(timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z"),
        "lists": entries,
    }
    # Compact, deterministic JSON with a trailing newline.
    payload = json.dumps(manifest, indent=2, ensure_ascii=False) + "\n"
    write_atomic(dist / "manifest.json", payload.encode("utf-8"))
    return failures, messages


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Build NullRoute DNS filter lists.")
    parser.add_argument("--sources", type=Path, default=DEFAULT_SOURCES, help="path to sources.json")
    parser.add_argument("--dist", type=Path, default=DEFAULT_DIST, help="output directory (default: lists/dist)")
    parser.add_argument("--seed-dir", type=Path, default=DEFAULT_SEED_DIR, help="seed files for --seed")
    parser.add_argument("--seed", action="store_true", help="build from local seed files without network access")
    parser.add_argument("--only", default="", help="comma-separated list ids to refresh")
    parser.add_argument("--timeout", type=float, default=45.0, help="per-request timeout in seconds")
    parser.add_argument("--workers", type=int, default=6, help="parallel downloads")
    parser.add_argument("--allow-partial", action="store_true", help="exit 0 even if some sources failed")
    args = parser.parse_args(argv)

    try:
        sources = load_sources(args.sources)
        only = {s.strip() for s in args.only.split(",") if s.strip()} or None
        failures, messages = build(
            sources,
            args.dist,
            seed_dir=args.seed_dir if args.seed else None,
            only=only,
            timeout=args.timeout,
            workers=args.workers,
        )
    except (OSError, ValueError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 2

    print(("Seed build" if args.seed else "Fetched build") + f" -> {args.dist}")
    print("\n".join(messages))
    total = 0
    try:
        manifest = json.loads((args.dist / "manifest.json").read_text(encoding="utf-8"))
        total = sum(int(e.get("domains", 0)) for e in manifest.get("lists", []))
    except (OSError, ValueError):
        pass
    print(f"Wrote manifest.json ({len(sources)} lists, {total} list entries before dedupe across lists)")
    if failures:
        print(f"{failures} source(s) failed to download.", file=sys.stderr)
        return 0 if args.allow_partial else 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
