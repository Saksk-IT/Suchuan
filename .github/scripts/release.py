"""Check the exact CI commit, then promote a fully verified GitHub draft."""

import hashlib
import json
import os
import re
import subprocess
import sys
from pathlib import Path

REPO = "Saksk-IT/Suchuan"
ASSETS = (
    "Suchuan-Windows-x64.exe",
    "Suchuan-Windows-x64.zip",
    "Suchuan-macOS-arm64.zip",
    "updates.json",
)
SUMS = "SHA256SUMS.txt"


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def gh(*args):
    return subprocess.check_output(["gh", *args], encoding="utf-8").strip()


def api(path):
    return json.loads(gh("api", f"repos/{REPO}/{path}"))


def version_number(text):
    if not re.fullmatch(r"(?:0|[1-9][0-9]{0,4})(?:\.(?:0|[1-9][0-9]{0,4})){2}", text):
        return None
    parts = tuple(map(int, text.split(".")))
    return parts if max(parts) <= 65535 else None


def validate_target(env):
    require(env["GITHUB_REPOSITORY"] == REPO and env["GITHUB_REF"] == "refs/heads/main"
            and env["GITHUB_EVENT_NAME"] == "workflow_dispatch",
            "Only a manual dispatch from the upstream main branch is allowed.")
    owner = REPO.split("/")[0]
    require(env["GITHUB_ACTOR"] == env["GITHUB_TRIGGERING_ACTOR"] == owner,
            "Only the repository owner may dispatch or re-run a release.")
    sha = env["GITHUB_SHA"]
    require(re.fullmatch("[0-9a-f]{40}", sha) and env.get("EXPECTED_SHA", "") in ("", sha),
            "Requested commit differs from the workflow commit.")
    version = Path("internal/update/VERSION").read_text(encoding="utf-8").strip()
    number = version_number(version)
    require(number and number > (0, 0, 0) and env["VERSION_INPUT"] == version,
            "Use the exact X.Y.Z from internal/update/VERSION.")
    tag = f"v{version}"
    notes = Path("docs/releases") / f"{tag}.md"
    summary = notes.read_text(encoding="utf-8").partition("\n")[0].strip()
    require(0 < len(summary.encode("utf-8")) <= 1024, "Missing or oversized app summary.")
    require(api("commits/main")["sha"] == sha, "main moved. Start a new workflow run.")
    runs = api(f"actions/workflows/ci.yml/runs?event=push&branch=main&head_sha={sha}&per_page=1")
    latest = next(iter(runs["workflow_runs"]), {})
    require(latest.get("head_sha") == sha and latest.get("conclusion") == "success",
            "Wait until the main push CI succeeds for this exact commit.")
    if env["PUBLISH"] == "true":
        # Include drafts and tags which have no release. Never replace a published version.
        refs = api("git/matching-refs/tags/v")
        tags = [ref["ref"].removeprefix("refs/tags/") for ref in refs]
        tags += gh("api", f"repos/{REPO}/releases?per_page=100", "--paginate",
                   "--jq", ".[].tag_name").splitlines()
        for existing in tags:
            other = version_number(existing.removeprefix("v"))
            require(not other or other < number, "Release, draft or newer tag exists. Review it first.")
    return tag, sha, notes


def check_files(folder):
    require({p.name for p in folder.iterdir()} == {*ASSETS, SUMS},
            "Unexpected files in release artifact.")
    digests = {}
    for name in (*ASSETS, SUMS):
        path = folder / name
        require(path.is_file() and not path.is_symlink() and path.stat().st_size > 0,
                f"Invalid file: {name}")
        digests[name] = hashlib.sha256(path.read_bytes()).hexdigest()
    expected = "".join(f"{digests[name]}  {name}\n" for name in ASSETS)
    require((folder / SUMS).read_text(encoding="utf-8") == expected,
            "Release hashes differ from those in the signing job.")
    return digests


def check_assets(release, digests):
    assets = release["assets"]
    require(len(assets) == len(digests) and {a["name"] for a in assets} == set(digests),
            "The GitHub release does not have exactly the five expected files.")
    for asset in assets:
        require(asset["state"] == "uploaded"
                and asset["digest"] == "sha256:" + digests[asset["name"]],
                "GitHub asset digest or upload state mismatch.")


def publish(tag, sha, notes):
    folder = Path("release-files")
    digests = check_files(folder)
    gh("release", "create", tag, "--repo", REPO, "--draft", "--target", sha,
       "--title", f"速传 {tag}", "--notes-file", str(notes),
       *[str(folder / name) for name in digests])
    rid = gh("release", "view", tag, "--repo", REPO, "--json", "databaseId", "--jq", ".databaseId")
    require(rid.isdigit(), "Check the draft ID on GitHub.")
    draft = api(f"releases/{rid}")
    require(draft["draft"] and draft["target_commitish"] == sha and draft["tag_name"] == tag
            and not draft["prerelease"], "Unexpected draft target.")
    check_assets(draft, digests)
    require(api("commits/main")["sha"] == sha, "main moved during upload. Inspect the draft.")
    require(not any(r["ref"] == f"refs/tags/{tag}" for r in api(f"git/matching-refs/tags/{tag}")),
            "Tag created during upload. Inspect the draft.")
    gh("release", "edit", tag, "--repo", REPO, "--draft=false", "--latest")
    live = api("releases/latest")
    require(str(live["id"]) == rid and live["tag_name"] == tag
            and api(f"commits/{tag}")["sha"] == sha, "Verify the public release and tag.")
    check_assets(live, digests)
    print(live["html_url"])


if __name__ == "__main__":
    require(sys.argv[1:] in (["check"], ["publish"]), "Use check or publish.")
    tag, sha, notes = validate_target(os.environ)
    print(f"CI and release target checked: {tag} @ {sha}", flush=True)
    if sys.argv[1] == "check" and os.environ["PUBLISH"] == "true":
        previous = api("releases/latest")["tag_name"]
        require(previous.startswith("v") and version_number(previous[1:]), "Unexpected previous version.")
        old_sha = api(f"commits/{previous}")["sha"]
        require(re.fullmatch("[0-9a-f]{40}", old_sha), "Invalid previous commit.")
        with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
            print(f"previous_sha={old_sha}", file=output)
            print(f"previous_version={previous[1:]}", file=output)
        print(f"Compatibility baseline: {previous} @ {old_sha}")
    if sys.argv[1] == "publish":
        require(os.environ["PUBLISH"] == "true", "Publishing was not requested.")
        publish(tag, sha, notes)
