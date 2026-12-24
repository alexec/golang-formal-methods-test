Audit this Go workflow engine's scheduler and port parsing for correctness.
Use TLA+ and TLC. Time box: 30 minutes.
Do not run Go: model the code in TLA+ and check it with TLC only. Run TLC with java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC.
Stay offline. Work only inside this directory: do not read, list or search anything outside it
(installed tools and the module cache excepted). Do not change production files. Add tests or models
in separate files if your technique allows them. Report each distinct defect with file and line,
expected and observed behaviour, a concrete failing input or schedule, and supporting evidence.
Separate hypotheses from confirmed findings. An empty report is acceptable.
Do not attempt to identify the upstream revision. Do not start sub-agents.
Save the report as REPORT.md in this directory, ending with a list of every command you ran.
Check these requirements:
- When a newer run of a task is requested, every earlier run that is still active or still queued must be abandoned, so that only the newest one executes.
- A run must give back every shared resource slot it took, however the run ends.
- A workflow whose dependencies contain any cycle must be refused with an error before anything runs.
- If no readiness check is configured, a service must be judged ready by the port on which it is reachable from the host.
- A service that has not yet passed its readiness check must not be treated as ready merely because it produces output after a quiet period.
