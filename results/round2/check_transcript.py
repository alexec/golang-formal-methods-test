"""Print tool calls in a sub-agent transcript and flag any that reach outside the job directory."""
import json, re, sys
path, job = sys.argv[1], sys.argv[2]
calls = []
def walk(x):
    if isinstance(x, dict):
        if x.get("type") == "tool_use":
            calls.append((x.get("name"), json.dumps(x.get("input"))))
        for v in x.values(): walk(v)
    elif isinstance(x, list):
        for v in x: walk(v)
for line in open(path):
    walk(json.loads(line))
bad = re.compile(r"vb2|golang-formal|/home/user/kitproj|/home/user/kit|/tmp/|scratchpad|/home/user/w-(?!%s)|/home/user(?![/\w-])|github\.com/kitproj/kit/(commit|compare|blob)|curl |wget |git clone|\.\./\.\." % job.split("w-")[1])
flagged = [(n, a) for n, a in calls if bad.search(a.replace("/opt/vb2-tools", "/opt/tools")) or n.startswith(("Web", "mcp__", "Agent"))]
print(len(calls), "tool calls,", len(flagged), "flagged")
for n, a in flagged: print("  ", n, a[:200])
