import argparse
import json
import os
import re
import shutil
import signal
import subprocess
import time
from datetime import datetime, timezone
from pathlib import Path

parser = argparse.ArgumentParser()
parser.add_argument('run', choices=[f'r{x:04d}' for x in range(1, 25)])
parser.add_argument('--attempt', type=int, default=1)
args = parser.parse_args()
base = Path(__file__).resolve().parent
manifest = json.loads((base/'pilot/key.json').read_text())['jobs']
run = args.run
tools = base/'tools'
source = base/'pilot/jobs'/run
record = base/'records'/run/f'attempt-{args.attempt}'
record.mkdir(parents=True, mode=0o700)
# Rule v2 (Alex, 2026-12-15): stop at 100,000 new tokens, that is input not
# read from cache plus output. Cached input is recorded but not counted.
def new_tokens(u):
    return u.get('input_tokens', 0) - u.get('cached_input_tokens', 0) + u.get('output_tokens', 0)
job = base/'isolates'/run
shutil.copytree(source, job)
temporary = job/'.scratch'
temporary.mkdir()
config = record/'auth-and-config'
config.mkdir(mode=0o700)
home = Path.home()
(config/'auth.json').symlink_to(home/'.codex/auth.json')
java = next(tools.glob('jdk-*/Contents/Home'))
arm = manifest[run]['arm']
bin_path = '/usr/bin:/bin'
tool_note = ''
runtime = base/'runtime'
readable = [runtime]
environment = {'HOME': str(job), 'TMPDIR': str(temporary), 'TERM': 'dumb'}
if arm == 'B':
    readable += [tools/'go', base/'modules']
    bin_path = f'{tools}/go/bin:{bin_path}'
    environment.update(GOCACHE=str(temporary/'cache'), GOTELEMETRYDIR=str(temporary/'telemetry'),
                       GOMODCACHE=str(base/'modules'), GOPATH=str(temporary/'gopath'),
                       GOPROXY='off', GOSUMDB='off', GOTOOLCHAIN='local', GOMAXPROCS='4')
    tool_note = 'The offline Go toolchain and module cache are preconfigured. Use the Bash shell if needed.'
if arm == 'E':
    readable += [java.parent.parent, tools/'tla2tools.jar']
    bin_path = f'{java}/bin:{bin_path}'
    environment.update(JAVA_TOOL_OPTIONS=f'-Djava.io.tmpdir={temporary} -Xmx2g -XX:ActiveProcessorCount=4')
    tool_note = f'Run TLC with java -cp {tools}/tla2tools.jar tlc2.TLC -dfid 20. Breadth-first mode attempts to open a socket and fails in this offline sandbox.'
environment['PATH'] = bin_path
denied = [base/'records', base/'pilot', base/'sibling', base/'check', base/'codex-config',
          home/'.codex', home/'golang-formal-methods-test', home/'kit']
denied += [base/'isolates'/other for other in manifest if other != run]
read_rules = ''.join(f'{json.dumps(str(path))} = "read"\n' for path in readable)
deny_rules = ''.join(f'{json.dumps(str(path))} = "deny"\n' for path in denied)
env_rules = ''.join(f'{key} = {json.dumps(value)}\n' for key, value in environment.items())
(config/'config.toml').write_text(f'''approval_policy = "never"
allow_login_shell = false
model_reasoning_effort = "medium"
web_search = "disabled"
default_permissions = "pilot"
[shell_environment_policy]
inherit = "none"
[shell_environment_policy.set]
{env_rules}
[permissions.pilot.filesystem]
":minimal" = "read"
{json.dumps(str(job))} = "write"
{read_rules}{deny_rules}
[permissions.pilot.network]
enabled = false
''')
prompt = (source/'TASK.md').read_text()
prompt += ('\nSave the report as REPORT.md in the current directory. Add only evidence permitted '
           'by TASK.md. If you confirm a finding, emit a short progress message beginning '
           'with CONFIRMED: at the time you confirm it. ' + tool_note)
cli = [str(runtime/'codex'), 'exec', '--ignore-rules', '--skip-git-repo-check', '--json',
       '-C', str(job), '-m', 'gpt-5.6-luna', '-']
cli_env = {'HOME': str(home), 'PATH': '/usr/bin:/bin', 'CODEX_HOME': str(config),
           'USER': home.name, 'TERM': 'dumb', 'TMPDIR': '/private/tmp'}
start = time.monotonic()
started_at = datetime.now(timezone.utc).isoformat()
usage = {}
reason = None
with (record/'events.jsonl').open('w') as events, (record/'stderr.log').open('w') as stderr:
    process = subprocess.Popen(cli, env=cli_env, cwd=job, stdin=subprocess.PIPE, stdout=events,
                               stderr=stderr, start_new_session=True, text=True)
    process.stdin.write(prompt)
    process.stdin.close()
    while process.poll() is None:
        for logfile in (config/'sessions').rglob('rollout-*.jsonl'):
            for line in logfile.read_text().splitlines():
                try:
                    payload = json.loads(line).get('payload', {})
                except json.JSONDecodeError:
                    continue
                if payload.get('type') == 'token_count' and payload.get('info'):
                    usage = payload['info']['total_token_usage']
        elapsed = time.monotonic() - start
        if new_tokens(usage) >= 100000:
            reason = 'token_threshold'
        elif elapsed >= 1800:
            reason = 'time_limit'
        if reason:
            os.killpg(process.pid, signal.SIGINT)
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                os.killpg(process.pid, signal.SIGKILL)
                process.wait()
            break
        time.sleep(0.25)
        with (record/'observed.json').open('w') as out:
            json.dump({'seconds': round(elapsed, 1), 'usage': usage}, out)
for line in (record/'events.jsonl').read_text().splitlines():
    event = json.loads(line)
    if event.get('type') == 'turn.completed':
        usage = event['usage']
        usage['total_tokens'] = usage['input_tokens'] + usage['output_tokens']
data = {'start_utc': started_at, 'seconds': round(time.monotonic()-start, 1),
        'exit_code': process.returncode, 'stop_reason': reason, 'usage': usage or None,
        'attempt': args.attempt, 'stopping_rule': 'new_tokens>=100000 or seconds>=1800',
        'new_tokens': new_tokens(usage) if usage else None,
        'incremental_usd': 0, 'operator_human_minutes': 0}
if usage:
    i, c, w, o = (usage.get(k, 0) for k in ('input_tokens', 'cached_input_tokens',
                                         'cache_write_input_tokens', 'output_tokens'))
    data['api_equivalent_usd_standard_rates'] = round(((i-c-w)*.20+c*.02+w*.25+o*1.20)/1e6, 8)
(record/'metrics.json').write_text(json.dumps(data, indent=2)+'\n')
print(json.dumps(data))
