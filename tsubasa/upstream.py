"""Select a published production pair. Only successful Releases advance the cursor."""
import json
import os
import re
import subprocess

MIHOMO = "MetaCubeX/mihomo"
TSUBASA = "AFK-in-RL/tsubasa"
MH = r"v[0-9]+\.[0-9]+\.[0-9]+"
TS = r"v[0-9]+\.[0-9]+"


def api(repo, path):
    return json.loads(subprocess.check_output(["gh", "api", f"repos/{repo}/{path}"]))


def releases(repo, pattern):
    entries = api(repo, "releases?per_page=100")
    return sorted((r["published_at"], r["tag_name"]) for r in entries
                  if not r["draft"] and not r["prerelease"] and r["published_at"]
                  and re.fullmatch(pattern, r["tag_name"]))


def next_pair(mh, ts, published):
    # If several releases arrived between checks, pick up one event per run.
    newest = mh[-1][1], ts[-1][1]
    if not published:
        return newest
    current = list(published[-1])
    pending = []
    for i, history in enumerate((mh, ts)):
        tags = [tag for _, tag in history]
        if current[i] not in tags:
            return newest if newest not in published else None
        pending.extend((stamp, i, tag) for stamp, tag in history[tags.index(current[i])+1:])
    for _, i, tag in sorted(pending):
        current[i] = tag
        if tuple(current) not in published:
            return tuple(current)
    return None


def select():
    mh, ts = releases(MIHOMO, MH), releases(TSUBASA, TS)
    newest = mh[-1][1], ts[-1][1]
    pinned = os.getenv("VERSION", "latest")
    if pinned != "latest":
        tag = "v" + pinned.removeprefix("v")
        if not re.fullmatch(TS, tag):
            raise SystemExit("Expected an official Tsubasa release such as v313.43")
        release = api(TSUBASA, f"releases/tags/{tag}")
        if release["draft"] or release["prerelease"]:
            raise SystemExit("Expected a published stable release")
        return newest[0], tag, tag == newest[1]
    if os.environ["GITHUB_EVENT_NAME"] == "push" or os.getenv("FORCE") == "true":
        return *newest, True
    # Older releases used a run number. Keep recognising them after the rename.
    pattern = rf"mihomo-({MH})-tsubasa-({TS})(?:-r[0-9]+)?"
    ours = releases(os.environ["GITHUB_REPOSITORY"], pattern)
    history = [re.fullmatch(pattern, tag).groups() for _, tag in ours]
    pair = next_pair(mh, ts, history)
    if pair:
        return *pair, True
    return None


def main():
    pair = select()
    if not pair:
        print("Both stable releases are already published. No build needed.")
        return
    version, tag, track = pair
    # Pin the tag and verify that it belongs to the production branch.
    kernel = api(MIHOMO, f"commits/{version}")["sha"]
    if not re.fullmatch("[0-9a-f]{40}", kernel):
        raise SystemExit("Invalid Mihomo commit")
    if api(MIHOMO, f"compare/{kernel}...Meta")["status"] not in ("identical", "ahead"):
        raise SystemExit(f"{version} is not on Meta yet")
    series, patch = tag[1:].split(".")
    module = f"v1.{int(series)}.{int(patch)}"
    with open(os.environ["GITHUB_OUTPUT"], "a") as out:
        print(f"kernel={kernel}\nmihomo={version}\ntsubasa={tag}\nmodule={module}", file=out)
        print(f"track={str(track).lower()}", file=out)
    print(f"Mihomo {version} (Meta, {kernel}) + Tsubasa {tag} ({module})")


if __name__ == "__main__":
    main()
