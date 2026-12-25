#!/usr/bin/env python3
"""Pick the job and company pages the Lighthouse watchdog audits.

A hard-coded job slug goes noindex once its posting closes, and the SEO floor
then fails although the site did not regress (#5366). So the watchdog resolves
live pages instead: the newest open tech job, and its employer.

Prints four URLs, one per line: the two static pages of
perf/lighthouse/lighthouserc.json, then the job page, then the company page.
Fails when nothing open can be picked: an empty answer must be a red run, not a
reason to audit fewer pages.
"""

import json
import os
import re
import sys
import urllib.request

BASE = os.environ.get("PERF_BASE_URL", "https://freehire.me").rstrip("/")
TIMEOUT = 30

# Slugs are lower-case ASCII words joined by hyphens. Anything else is refused
# rather than spliced into a URL.
SLUG = re.compile(r"[a-z0-9]+(?:-[a-z0-9]+)*\Z")


def get_json(path):
    # Cloudflare turns Python's default User-Agent away with a 1010.
    headers = {
        "Accept": "application/json",
        "User-Agent": "freehire-lighthouse-watchdog",
    }
    request = urllib.request.Request(BASE + path, headers=headers)
    with urllib.request.urlopen(request, timeout=TIMEOUT) as response:
        return json.load(response)


def pick(data):
    """Return (job slug, company slug) for the first open job, else None."""
    for job in data:
        if job.get("closed_at"):
            continue
        job_slug, company_slug = job.get("public_slug"), job.get("company_slug")
        if SLUG.match(job_slug or "") and SLUG.match(company_slug or ""):
            return job_slug, company_slug
    return None


def main():
    jobs = get_json("/api/v1/jobs/search?is_tech=tech&limit=20").get("data") or []
    picked = pick(jobs)
    if not picked:
        sys.exit("No open tech job in /api/v1/jobs/search: nothing to audit.")
    job_slug, company_slug = picked
    page = get_json(f"/api/v1/companies/{company_slug}").get("data") or {}
    # The page names the canonical slug of a company another one absorbed.
    company_slug = (page.get("company") or {}).get("slug") or company_slug
    if all(job.get("closed_at") for job in page.get("jobs") or []):
        sys.exit(f"/companies/{company_slug} lists no open job: nothing to audit.")
    print(f"{BASE}/")
    print(f"{BASE}/companies")
    print(f"{BASE}/jobs/{job_slug}")
    print(f"{BASE}/companies/{company_slug}")


if __name__ == "__main__":
    main()
