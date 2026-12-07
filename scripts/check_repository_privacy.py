"""Reject private assets in Git, including files deleted in later commits.

Shared build/CI tooling and synthetic snapshot SQL are intentionally public.
This checks paths; Gitleaks separately checks content for exposed credentials.
"""

import json
import re
import subprocess
import sys


PRIVATE_PATHS = re.compile(
    r"(?:"
    r"(?:.*/)?migrations/.*\.sql"
    r"|internal/database/testdata/legacy_pilot\.sql"
    r"|internal/pilot/schema\.sql"
    r"|scripts/(?:Install-CatalogSuite|Manage-CatalogApi|Refresh-EmulatorCatalog"
    r"|Set-CatalogConnection|Set-DriveAuthentication|Copy-AzureAdminToken)\.ps1"
    r"|(?:.*/)?\.env(?:\..+)?"
    r"|(?:.*/)?[^/]+\.(?:pfx|p12|key|credential|clixml)"
    r"|(?:.*/)?[^/]*service[-_]account[^/]*\.json"
    r"|(?:\.cache|artifacts|private|credentials|secrets)/.*"
    r")\Z",
    re.IGNORECASE,
)


def is_private(path):
    # The explicit example is public documentation, not an environment file.
    return bool(PRIVATE_PATHS.fullmatch(path)) and path.rsplit("/", 1)[-1] != ".env.example"


def git_paths(*args):
    result = subprocess.run(
        ["git", "-c", "core.quotepath=false", *args],
        check=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    # Git emits a newline between commit records even with -z name-only output.
    return {value.decode("utf-8", errors="replace").lstrip("\n") for value in result.stdout.split(b"\0") if value}


def main():
    paths = git_paths("ls-files", "-z")
    paths.update(git_paths("log", "--all", "--format=", "--name-only", "--diff-filter=ACMR", "-z"))
    blocked = sorted(path for path in paths if is_private(path))
    if blocked:
        print("Private assets found in the index or reachable history:")
        for path in blocked:
            print("  " + json.dumps(path))
        print("Restore private dependencies from the artifact feed; remove tracked copies and review history cleanup.")
        return 1
    print("No private asset paths found in the index or reachable history.")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except subprocess.CalledProcessError:
        print("Git history inspection failed; privacy check did not complete.", file=sys.stderr)
        sys.exit(2)
