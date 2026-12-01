#!/usr/bin/env bash
# update-acp-registry.sh — refresh the ACP registry snapshot orch ships.
#
# orch resolves an ACP agent id (backend acp) against internal/acp/registry.json,
# embedded in the binary: no runtime call to the registry's CDN
# (.github/review/CHECKLIST.md rule 7). Run this before a release; ids it does
# not list go in config.yaml's acp.agents.
set -euo pipefail
cd "$(dirname "$0")/.."
url="https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json"
curl -fsSL "$url" | python3 -I -c '
import json, sys, datetime
d = json.load(sys.stdin)
keep = {"npx", "uvx"}
agents = []
for a in d["agents"]:
    dist = {k: v for k, v in a["distribution"].items() if k in keep}
    if "binary" in a["distribution"]:
        dist["binary"] = {p: {"cmd": b.get("cmd", ""), "args": b.get("args", [])} for p, b in a["distribution"]["binary"].items()}
    agents.append({"id": a["id"], "name": a.get("name", ""), "version": a.get("version", ""), "distribution": dist})
out = {"fetched": datetime.date.today().isoformat(), "source": sys.argv[1], "agents": agents}
json.dump(out, sys.stdout, indent=1, sort_keys=True)
print()
' "$url" > internal/acp/registry.json
echo "internal/acp/registry.json: $(python3 -I -c 'import json;print(len(json.load(open("internal/acp/registry.json"))["agents"]))') agents"
