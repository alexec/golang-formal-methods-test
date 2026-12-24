# vb3-tools

Verification tools for Go. Container: Ubuntu 24.04, Go 1.27.5, Java 21, spin 6.5.2.
All paths are absolute under /opt/vb3-tools. Smoke tests are in /opt/vb3-tools/smoke.

Setup for every section:

    T=/opt/vb3-tools; export PATH=$T/bin:$PATH

| Tool | State | Main restriction |
|---|---|---|
| Gobra v26.09 | works | no generics; few std stubs; annotations by hand |
| Gomela f92ad583f + patch | works | upstream master is broken; methods of generic types skipped; bounded |
| GCatch f39ad0c | partly | only code and std library of Go 1.16 |
| go2lean v0.9.0 | works | subset of Go; see `go2lean needs` |
| Goose + Perennial 5aeb94c | works | now Lean 4, not Rocq; manual proofs; partial correctness |

## Gobra — WORKS

- Version: v26.09 (d2c5af5), built from source with sbt 1.13.0, because the guessed release jar URLs gave 404 and the
  releases page and API were refused (403). Jar: $T/gobra/gobra.jar. Z3 4.16.0 (Z3 GitHub release). Wrapper: $T/bin/gobra (4 GB heap).
- Rebuild: $T/gobra/build.sh. Two local changes: the ANTLR jar comes from Maven Central (genparser.config), and
  viperserver/silicon/build.sbt line 33 takes com.microsoft.z3.jar from the Z3 release, as www.sosy-lab.org is blocked.
  repo1.maven.org gave HTTP 429 often; the script waits and retries (about 40 attempts in all), then 5 min of compiling.
- Run (exit 0 = proved, exit 1 = errors); annotations are `// @` or `/*@ @*/` comments in .go files:

      gobra -g /tmp/gobra-out -i file.go                                      # one file
      gobra -g /tmp/gobra-out --projectRoot $PWD -I $PWD -p ./pkg             # a package, from the module root
      gobra --overflow ...                                                    # also check integer overflow

- WITHOUT --overflow, integers do not overflow in the model: smoke/gobra/good.go passes, and fails with --overflow.
- Smoke: gobra -g /tmp/g -i $T/smoke/gobra/good.go (0 errors); bad.go (2 errors: invariant, index).
  Mutex invariant: cd $T/smoke/gobra/modern; package mu (0 errors), package mubad (1 error, "Fold might fail").
- Limits: no Go type parameters (parse error "no viable alternative at input '['"). Std library stubs only for parts of bytes,
  encoding, errors, fmt, net, strconv, strings, sync, time; another import is an error ("No existing directory found
  for import path 'slices'"), and needs a hand-written stub (trusted). About 10-15 s per run.

## Gomela — WORKS (at an older commit, with small local fixes)

- Version: github.com/nicolasdilley/gomela commit f92ad583f (2023-02-24) plus $T/gomela/gomela.patch.
  Upstream master (7d8b638) does NOT work: commit 87f0f5809 ("no-close update") and b115cd2fd
  generate Promela that spin rejects ("incomplete structure ref 'ch_ch'", "proctype receiver not found").
- Local changes: golang.org/x/tools 0.1.5 -> 0.54.0 (the old one panics on the Go 1.27 standard library);
  results path bug ("./"+absolute path); upstream fix d212f9bc9 (nil `if` init) ported.
- gcc warnings in spin's pan.c make Gomela report "the model is not executable". The wrapper
  $T/bin/gomela puts $T/gomela/quietcc (gcc -w) first on PATH. Do not call gomela-real directly.
- Run, from the Go module root, one package directory at a time, with an empty results directory:

      gomela /tmp/gomela-out ./pkgdir          # bounds 0,1,3 for each unknown parameter
      gomela /tmp/gomela-out2 ./pkgdir 0 2 4   # your own bounds
      cat /tmp/gomela-out/verification.csv /tmp/gomela-out/log.csv

  config.yaml's comm_par_values is read but not used by this command; the "no ./config.yaml" message is harmless.
  "Model deadlock : true" with "Blocked operations" is a finding. log.csv has "MODEL ERROR" for each function
  that was not modelled: READ IT, a function with no model is not verified.
  Extra flags: GOMELA_FLAGS="-timeout 60" gomela ...
- Smoke: cd $T/smoke/gomela; gomela /tmp/g1 ./good  (deadlock false);  gomela /tmp/g2 ./bad  (deadlock true, hello.go:13)
- Limits: message passing, WaitGroup and mutex skeleton only; data is ignored, so it has false alarms and misses
  value-dependent bugs. Bounded parameters. Methods of generic types are not modelled ("receiver ... was not an
  ident"). SILENT MISS: a method that locks a mutex field of its receiver twice (smoke/gomela/modern/field, C.Bad) gets no
  model and no message. Always compare the list of .pml files with the functions that you wanted to check. Channels and
  mutexes that a function makes itself, also in a struct literal, are modelled.

## GCatch — PARTLY (works, but only on code that builds with Go 1.16)

- Version: github.com/system-pclub/GCatch master f39ad0c, built with Go 1.16.15 ($T/go/go1.16.15) in GOPATH mode,
  with x/xerrors 5ec99f83aff1, x/mod v0.10.0, x/sys v0.7.0; Ubuntu libz3-dev 4.8.12. No source changes.
- It must see the Go 1.16 standard library: its vendored go/types does not know generics. With Go 1.18.10 or 1.27.5
  on PATH it fails in the standard library ("undeclared name: any", "expected '(', found '['").
- Run on a module (the code must build with Go 1.16: no generics, no `any`, no range-over-int, no new std packages,
  and the same for every dependency):

      export PATH=$T/go/go1.16.15/bin:$PATH GOROOT=$T/go/go1.16.15 GOTOOLCHAIN=local
      GCatch -mod -mod-abs-path=/abs/module/root -mod-module-path=<import path of the package> \
        -checker=BMOC:NBMOC:unlock:double:conflict:structfield:fatal -compile-error

  or in GOPATH mode: GO111MODULE=off GOPATH=/x GCatch -path=/x/src/pkg -include=pkg -checker=BMOC:...
- For newer code: extract the concurrent code by hand to Go 1.16 (state in the study that this is a port).
- Smoke: GO111MODULE=off GOPATH=$T/smoke/gcatch GCatch -path=$T/smoke/gcatch/src/bad -include=bad -checker=BMOC:NBMOC
  reports the goroutine leak at main.go:13; with src/good / -include=good there is no report.
  Module mode: $T/smoke/gcatch-mod/nogen (reports a leak and a double lock).
- Limits: a static bug finder, not a verifier: no report is not a proof. No annotations. The exit code does not show findings.

## go2lean — WORKS

- Version: github.com/kitproj/go2lean v0.9.0 ($T/bin/go2lean); Lean 4.36.0, from the GitHub release,
  linked in elan 4.5.0 as leanprover/lean4:v4.36.0 (release.lean-lang.org is blocked, so elan cannot download).
- Setup and run, in the Go module:

      export ELAN_HOME=$T/lean/elan PATH=$T/lean/elan/bin:$PATH LEAN_NUM_THREADS=2
      go2lean init                 # first time; adds lakefile.toml, lean-toolchain
      go2lean needs ./...          # what cannot be translated
      go2lean check ./pkg          # exit 0 = proved, exit 1 = a proof failed
      go2lean refute ./pkg.F 5 0 1 # prove that a contract is false for an input
      go2lean explore ./pkg        # search //lean:system programs; smoke: ./conc reports DEADLOCK

- The first check in a new module clones go2lean from GitHub and builds its library: about 2 min 20 s. Then seconds.
- Smoke: cd $T/smoke/go2lean; go2lean check ./good (passes); go2lean check ./bad (fails, exit 1; refute gives Clamp(5,0,1)).
- Limits: see $T/src/go2lean/docs/subset.md and trust.md. Contracts in //lean: comments; hard proofs are written in Lean.

## Goose + Perennial — WORKS (Lean 4, NOT Rocq/Coq)

- Upstream has moved: github.com/goose-lang/goose now says "Development has moved to mit-pdos/perennial", and Perennial's
  primary branch is Lean 4 on iris-lean. So no Rocq was installed. Any plan that says "Goose = Coq" is out of date.
- Version: github.com/mit-pdos/perennial 5aeb94c (2026-12-21), with goose and proofgen built from its goose/ directory;
  Lean 4.37.0 (GitHub release, linked in elan); Go 1.26.11 ($T/go/go1.26.11), the toolchain Perennial's standard library
  models are made with.
- Built: Perennial.Proof.ProofPrelude and Perennial.Proof.sync, about 16 min with 2 CPUs. Other modules (time, context,
  channel examples) are built by lake on demand: allow for more time at the first import.
- Run (project layout: copy $T/smoke/goose, which reuses the built Perennial through packagesDir and path in lakefile.toml):

      export ELAN_HOME=$T/lean/elan LEAN_NUM_THREADS=2 GOTOOLCHAIN=local
      export PATH=$T/go/go1.26.11/bin:$T/lean/elan/bin:$T/bin:$PATH
      goose    -lean-root <gomodule>=Smoke -out Smoke/Code           -configdir Smoke/Code -dir . ./pkg
      proofgen -lean-root <gomodule>=Smoke -out Smoke/GeneratedProof -configdir Smoke/Code -dir . ./pkg
      # write Smoke/Proof/X.lean by hand, then
      lake build Smoke.Proof.X       # exit 0 = proved
      # then check "#print axioms <theorem>": only propext, Classical.choice, Quot.sound (no sorryAx)

- Smoke: cd $T/smoke/goose; lake build Smoke.Proof.Good (Max is >= both arguments: proved);
  lake env lean wrong/Bad.lean (Max <= a: fails, exit 1).
- Limits: proofs are manual separation-logic proofs in Lean (see $T/src/perennial/docs/PERENNIAL_PROOF_TUTORIAL.md).
  Partial correctness: a proof does NOT exclude deadlock or non-termination. Known unsound corners are in
  docs/KNOWN_LIMITATIONS.md. go.mod must not ask for a Go newer than 1.26.11.
