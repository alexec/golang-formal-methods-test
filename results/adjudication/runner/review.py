"""Run one blind adjudication of a review packet in the offline Codex sandbox.

review.py P01 [--attempt N]
The reviewer sees only the packet's source and CLAIMS.md. It does not see the run ID,
the method, the prompt mode, the answer key or other packets.
"""
import argparse, json, os, shutil, signal, subprocess, time
from datetime import datetime, timezone
from pathlib import Path

TARGETS = """\
T1. Duplicate dispatch: one dependency notification path lets the scheduler start (and succeed) the same child job twice when it should run once.
T2. Stale stall overwrite: a stall timer or stall callback can overwrite a final phase (succeeded or failed) with "stalled", because the check and the update are not atomic.
T3. Blocked status channel: with the UI disabled, goroutines block forever sending on the status-event channel because nothing drains it.
T4. Invalid port string accepted: the string port parser (Port.Unstring) accepts malformed port strings, for example an empty component in ":8080" or an out-of-range value in "70000:80".
T5. Premature hook cancellation: on normal shutdown, a running lifecycle hook is cancelled before it completes, so its effect is missing after the program returns.
"""

PROMPT = """You are an independent adjudicator. The current directory has a Go source snapshot in source/ and a list of
claimed defects in CLAIMS.md. Another auditor made the claims. Some details about how they were found are withheld.

For each numbered claim in CLAIMS.md, decide whether it is a real defect in this snapshot:
- confirmed: you found a concrete trigger (inputs or an interleaving) and confirmed it against the actual source.
  Prefer a small Go test or program that shows the wrong behaviour. Reasoning about the code alone is not enough
  unless no executable trigger is possible; then say so in notes.
- not_confirmed: the claim is wrong, not reachable, or you could not show a concrete trigger. Say why.
- duplicate: the same root cause as an earlier claim in this file. Give the earlier claim number.
Count each distinct root cause once. Do not search for new defects. Do not try to identify the upstream revision.

Then, for each confirmed root cause only, say which of these target descriptions it matches, or "none".
Match only when the root cause is the same, not just the same area of code.
{targets}
Write VERDICTS.json in the current directory with this shape:
{{"claims": [{{"claim": 1, "title": "...", "verdict": "confirmed|not_confirmed|duplicate", "duplicate_of": null,
  "root_cause": "one sentence", "location": "file:line", "trigger": "inputs or interleaving",
  "evidence": "what you ran and what it showed", "target": "T1|T2|T3|T4|T5|none|null", "notes": "limits, doubts"}}]}}
If CLAIMS.md has no claims, write {{"claims": []}}. Also write ADJUDICATION.md with a short explanation per claim.
Put any test code under adjudication/ or as *_adjudication_test.go files in source/.
Tools: the offline Go toolchain and module cache are preconfigured; run Go from source/. There is no network.
Always run go test with -timeout 120s. When a claim is that something hangs or blocks, give the test its own
deadline (for example a select with time.After) so that it reports the hang instead of waiting forever.
"""

parser = argparse.ArgumentParser()
parser.add_argument('packet')
parser.add_argument('--attempt', type=int, default=1)
args = parser.parse_args()
base = Path.home()/'verifybench-coordinator'; review = base/'review'
packets = Path.home()/'verifybench-review'/'packets'
packet = args.packet
record = review/'records'/packet/f'attempt-{args.attempt}'
record.mkdir(parents=True, mode=0o700)
job = review/'isolates'/packet
shutil.copytree(packets/packet, job)
temporary = job/'.scratch'; temporary.mkdir()
config = record/'auth-and-config'; config.mkdir(mode=0o700)
home = Path.home()
(config/'auth.json').symlink_to(home/'.codex/auth.json')
tools = base/'tools'
readable = [base/'runtime', tools/'go', base/'modules']
environment = {'HOME': str(job), 'TMPDIR': str(temporary), 'TERM': 'dumb',
               'PATH': f'{tools}/go/bin:/usr/bin:/bin',
               'GOCACHE': str(temporary/'cache'), 'GOTELEMETRYDIR': str(temporary/'telemetry'),
               'GOMODCACHE': str(base/'modules'), 'GOPATH': str(temporary/'gopath'), 'GOPROXY': 'off',
               'GOSUMDB': 'off', 'GOTOOLCHAIN': 'local', 'GOMAXPROCS': '4', 'GOFLAGS': '-mod=mod'}
denied = [review/'records', review/'sealed', review/'review.py', home/'.codex', home/'.agents',
          home/'golang-formal-methods-test', home/'kit', packets]
denied += [review/'isolates'/p for p in os.listdir(review/'isolates') if p != packet]
rules = ''.join(f'{json.dumps(str(p))} = "read"\n' for p in readable)
rules += ''.join(f'{json.dumps(str(p))} = "deny"\n' for p in denied)
env_rules = ''.join(f'{k} = {json.dumps(v)}\n' for k, v in environment.items())
(config/'config.toml').write_text(f'''approval_policy = "never"
allow_login_shell = false
model_reasoning_effort = "high"
web_search = "disabled"
default_permissions = "review"
[shell_environment_policy]
inherit = "none"
[shell_environment_policy.set]
{env_rules}
[permissions.review.filesystem]
":minimal" = "read"
{json.dumps(str(job))} = "write"
{rules}
[permissions.review.network]
enabled = false
''')
prompt = PROMPT.format(targets=TARGETS)
cli = [str(base/'runtime'/'codex'), 'exec', '--ignore-rules', '--skip-git-repo-check', '--json',
       '-C', str(job), '-m', 'gpt-5.6-terra', '-']
cli_env = {'HOME': str(home), 'PATH': '/usr/bin:/bin', 'CODEX_HOME': str(config), 'USER': home.name,
           'TERM': 'dumb', 'TMPDIR': '/private/tmp'}
def new_tokens(u):
    return u.get('input_tokens', 0) - u.get('cached_input_tokens', 0) + u.get('output_tokens', 0)
start = time.monotonic(); wall = time.time(); started_at = datetime.now(timezone.utc).isoformat(); usage = {}; reason = None
with (record/'events.jsonl').open('w') as events, (record/'stderr.log').open('w') as stderr:
    process = subprocess.Popen(cli, env=cli_env, cwd=job, stdin=subprocess.PIPE, stdout=events, stderr=stderr,
                               start_new_session=True, text=True)
    process.stdin.write(prompt); process.stdin.close()
    while process.poll() is None:
        for logfile in (config/'sessions').rglob('rollout-*.jsonl'):
            for line in logfile.read_text().splitlines():
                try:
                    payload = json.loads(line).get('payload', {})
                except json.JSONDecodeError:
                    continue
                if payload.get('type') == 'token_count' and payload.get('info'):
                    usage = payload['info']['total_token_usage']
        elapsed = max(time.monotonic() - start, time.time() - wall)
        reason = 'token_threshold' if new_tokens(usage) >= 200000 else 'time_limit' if elapsed >= 1800 else None
        if reason:
            os.killpg(process.pid, signal.SIGINT)
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                os.killpg(process.pid, signal.SIGKILL); process.wait()
            break
        time.sleep(0.5)
for line in (record/'events.jsonl').read_text().splitlines():
    event = json.loads(line)
    if event.get('type') == 'turn.completed':
        usage = event['usage']
data = {'packet': packet, 'attempt': args.attempt, 'model': 'gpt-5.6-terra', 'effort': 'high',
        'codex_cli': '0.177.4', 'go': '1.27.4',
        'start_utc': started_at, 'seconds': round(max(time.monotonic() - start, time.time() - wall), 1), 'exit_code': process.returncode,
        'stop_reason': reason, 'usage': usage or None, 'new_tokens': new_tokens(usage) if usage else None,
        'stopping_rule': 'new_tokens>=200000 or seconds>=1800', 'incremental_usd': 0}
(record/'metrics.json').write_text(json.dumps(data, indent=2) + '\n')
print(json.dumps(data))
