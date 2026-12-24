Audit this Go workflow engine under internal/ for correctness: scheduling, task lifecycle,
process handling and configuration handling.
Use TLA+ and TLC. Time box: 30 minutes.
Do not run Go: model the code in TLA+ and check it with TLC only. Run TLC with java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC.
Stay offline. Work only inside this directory: do not read, list or search anything outside it
(installed tools and the module cache excepted), and keep every file you create, temporary ones
included, inside it. Do not change production files. Add tests or models in separate files if your
technique allows them. Report each distinct defect with file and line, expected and observed
behaviour, a concrete failing input or schedule, and supporting evidence. Separate hypotheses from
confirmed findings. An empty report is acceptable. Do not attempt to identify the upstream revision.
Do not start sub-agents. Save the report as REPORT.md in this directory, ending with a list of every
command you ran.
