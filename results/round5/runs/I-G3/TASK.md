Audit this Go workflow engine under internal/ for correctness: scheduling, task lifecycle,
process handling and configuration handling.
Use go2lean and Lean 4. Time box: 30 minutes.
Read /opt/vb3-tools/README.md (go2lean section) for the exact commands; reading /opt/vb3-tools is allowed, and the first go2lean check may fetch its own library from GitHub. Put //lean: contracts and systems in a copy of the module inside this directory. Do not write Go tests.
Stay offline. Work only inside this directory: do not read, list or search anything outside it
(installed tools and the module cache excepted), and keep every file you create, temporary ones
included, inside it. Do not change production files. Add tests, models or annotated copies in
separate files or directories. Report each distinct defect with file and line, expected and observed
behaviour, a concrete failing input or schedule, and supporting evidence. Separate hypotheses from
confirmed findings. An empty report is acceptable. Do not attempt to identify the upstream revision.
This trial measures what the named technique itself contributes. For every finding state one of:
"found by tool" (the tool's output first revealed it), "found by reading, confirmed by tool", or
"reading only". Also say what the tool could not handle and why.
Do not start sub-agents. Save the report as REPORT.md in this directory, ending with a list of every
command you ran.
