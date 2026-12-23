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
- A service must be declared failed only after the configured number of failed health checks in a row.
- A task must not start until all of its dependencies are complete or ready.
- A task that is configured to restart on failure must be started again after it fails.
- A port mapping that is written out and read back must have the same container port and host port as before.
- A task may be skipped as up to date only if every one of its outputs is newer than all of its sources.
