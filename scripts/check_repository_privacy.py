"""Reject private assets in Git, including files deleted in later commits.

By default inspect the index, HEAD, branches, tags and remote-tracking refs.
Local stashes and app recovery refs are retained but are not published history.
CI and mirror audits opt into every ref with --include-local-recovery-refs.
This never changes refs. Gitleaks separately checks credential contents.
"""

import argparse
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
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--include-local-recovery-refs",
        action="store_true",
        help="Scan all refs, including local stashes and app recovery checkpoints (used by CI and mirror audits).",
    )
    args = parser.parse_args()
    revisions = ["--all"] if args.include_local_recovery_refs else ["HEAD", "--branches", "--tags", "--remotes"]
    paths = git_paths("ls-files", "-z")
    paths.update(git_paths("log", *revisions, "--format=", "--name-only", "--diff-filter=ACMR", "-z"))
    scope = "all-ref history" if args.include_local_recovery_refs else "publishable history (HEAD, branches, tags and remotes)"
    blocked = sorted(path for path in paths if is_private(path))
    if blocked:
        print(f"Private assets found in the index or {scope}:")
        for path in blocked:
            print("  " + json.dumps(path))
        print("Restore private dependencies from the artifact feed; remove tracked copies and review history cleanup.")
        return 1
    print(f"No private asset paths found in the index or {scope}.")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except subprocess.CalledProcessError:
        print("Git history inspection failed; privacy check did not complete.", file=sys.stderr)
        sys.exit(2)
