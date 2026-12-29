#!/usr/bin/env python3
"""Creates one GitHub issue for each roadmap item. Previews unless --create is given."""
import json, pathlib, re, subprocess, sys

paths = pathlib.Path(__file__).resolve().parent / "docs" / "paths"

# The same names and colors as in SalesCompel and SignXLine.
LABELS = [
    ("path", "0e8a16", "A claimable roadmap item (docs/paths)"),
    ("claimed", "d93f0b", "Claimed by a contributor; see assignee"),
    ("maintainer-only", "000000", "Reserved for the maintainer"),
    ("roadmap-vote", "5319e7", "Roadmap item: add a 👍 to vote for it"),
    ("feature-request", "c5def5", "Request for a feature not on the roadmap"),
    ("track:f", "333333", "Track F: Foundation"),
    ("track:e", "0052cc", "Track E: People"),
    ("track:a", "b60205", "Track A: Access and privacy"),
    ("track:t", "fbca04", "Track T: Time off"),
    ("track:r", "5319e7", "Track R: Reviews"),
    ("track:n", "c5def5", "Track N: Notifications"),
    ("track:h", "1d76db", "Track H: Hiring"),
    ("track:o", "d4c5f9", "Track O: Onboarding"),
    ("track:i", "006b75", "Track I: Moving from BambooHR"),
    ("track:c", "0e8a16", "Track C: Compatible API"),
    ("track:p", "fef2c0", "Track P: Payroll"),
    ("track:l", "666666", "Track L: Release"),
]

VOTE = """

**Vote with a 👍 on this issue** if you need it. Please don't comment just to +1. It comes after 0.1.0, and [votes help set the order](https://github.com/{repo}/blob/HEAD/docs/paths/README.md#voting)."""


def gh(*args, stdin=None):
    done = subprocess.run(["gh", *args], input=stdin, capture_output=True, text=True)
    if done.returncode:
        raise SystemExit(f"gh {' '.join(args[:3])} failed: {done.stderr.strip()}")
    return done.stdout.strip()


def main():
    args = [a for a in sys.argv[1:] if a != "--create"]
    if len(args) != 1 or not re.fullmatch(r"[\w.-]+/[\w.-]+", args[0]):
        raise SystemExit("usage: create_issues.py OWNER/REPO [--create]")
    repo, create = args[0], "--create" in sys.argv
    items = json.loads((paths / "items.json").read_text())
    if not create:
        for i in items:
            print(f"{i['title']}  [{', '.join(i['labels'])}]  needs: {', '.join(i['needs']) or 'nothing'}")
        print(f"\n{len(items)} issues. Nothing was created. Add --create to make them in {repo}.")
        return

    for name, color, text in LABELS:
        gh("label", "create", name, "-R", repo, "--color", color, "--description", text, "--force")
    found = {i["title"]: i["number"] for i in json.loads(gh("issue", "list", "-R", repo, "--label", "path", "--state", "all", "--limit", "500", "--json", "number,title"))}
    number, new = {}, set()
    for i in items:  # every item is listed after what it needs, or gets its text in the second pass
        if i["title"] in found:
            number[i["id"]] = found[i["title"]]
            continue
        url = gh("issue", "create", "-R", repo, "--title", i["title"], "--body", "Being filled in.", *[x for l in i["labels"] for x in ("--label", l)])
        number[i["id"]] = int(url.rsplit("/", 1)[1])
        new.add(i["id"])
        print("created", url)

    def fill(text):
        text = re.sub(r"\{\{issue:(\w+)\}\}", lambda m: f"[#{number[m[1]]}](https://github.com/{repo}/issues/{number[m[1]]})", text)
        return re.sub(r"\{\{ref:(\w+)\}\}", lambda m: f"#{number[m[1]]}", text)

    for f in paths.glob("*.md"):
        f.write_text(fill(f.read_text()))
    for i in items:
        needs = ", ".join(f"#{number[n]} ({n})" for n in i["needs"]) or "nothing"
        body = f"**Needs:** {needs}\n\n**Brief:** https://github.com/{repo}/blob/HEAD/docs/paths/{i['slug']}.md\n\nTo take this item, comment `claiming`. The [roadmap](https://github.com/{repo}/blob/HEAD/docs/paths/README.md#claiming) has the rules."
        if "roadmap-vote" in i["labels"]:
            body += VOTE.format(repo=repo)
        gh("issue", "edit", str(number[i["id"]]), "-R", repo, "--body-file", "-", stdin=body)
        if i["id"] not in new:
            continue
        for n in i["needs"]:
            blocker = gh("api", f"repos/{repo}/issues/{number[n]}", "--jq", ".id")
            link = subprocess.run(["gh", "api", "-X", "POST", f"repos/{repo}/issues/{number[i['id']]}/dependencies/blocked_by", "-F", f"issue_id={blocker}"], capture_output=True, text=True)
            if link.returncode:
                print(f"couldn't mark {i['id']} as blocked by {n}. The issue text still says it.")
    print(f"\nDone: {len(new)} created, {len(items) - len(new)} already there. Commit docs/paths.")


main()
