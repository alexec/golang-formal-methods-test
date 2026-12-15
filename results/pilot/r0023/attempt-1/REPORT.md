# Scheduler and port-parsing audit

Scope: manual source review only, limited to scheduler behavior and port parsing/use. No program, test, build, network access, or production-file modification was performed.

## Confirmed findings

### 1. Numeric port values wrap instead of being range-checked

Location: [internal/types/ports.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/types/ports.go:31-34)

Expected behavior: every accepted numeric port must preserve the JSON value and reject values outside the representable port range (and negative values).

Observed behavior: the scalar path unmarshals into `int`, then converts unconditionally to `uint16`. This differs from the string path in [internal/types/port.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/types/port.go:44-56), where `strconv.ParseUint(..., 16)` returns an error for out-of-range input.

Concrete failing inputs:

```json
{"ports": 65536}
{"ports": -1}
```

The first produces `Port{ContainerPort: 0}`; the second produces `Port{ContainerPort: 65535}`. The same issue applies to a numeric element in a ports array only when that element is represented through the scalar `Ports` form; object-form `uint16` fields and string-form ports reject overflow. These wrapped values can then be passed to container port creation, readiness probing, or Kubernetes port mapping.

Evidence: [internal/types/ports.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/types/ports.go:31-34) performs the narrowing conversion without checking the `int`; [internal/types/port.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/types/port.go:44-56) demonstrates the inconsistent checked string path.

### 2. `ports: null` becomes a zero-valued port

Location: [internal/types/ports.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/types/ports.go:31-34)

Expected behavior: JSON `null` for an optional ports field should mean no ports (nil/empty), or be rejected explicitly.

Observed behavior: unmarshalling JSON `null` into the local `int` succeeds with zero, after which the code appends `Port{ContainerPort: 0}` and returns nil.

Concrete failing input:

```json
{"tasks":{"svc":{"ports":null}}}
```

The task receives a non-empty ports slice containing port zero. Since `Task.GetType` treats any non-empty ports slice as a service ([internal/types/task.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/types/task.go:204-211)), this changes task classification and sends an invalid/default port into later scheduling and process setup.

Evidence: [internal/types/ports.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/types/ports.go:31-34) has no explicit null check and appends after the successful `json.Unmarshal` call.

### 3. The scheduler reports host port zero instead of the effective default

Location: [internal/run.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/run.go:323-328)

Expected behavior: when `HostPort` is zero, the UI/log output should report the effective host port, which the port model defines as `ContainerPort`.

Observed behavior: the scheduler prints the raw `port.HostPort` field. `Port.GetHostPort` explicitly defines zero as default-to-container ([internal/types/port.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/types/port.go:69-75)); container setup uses that helper ([internal/proc/container.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/proc/container.go:226-235)), so execution and displayed URL disagree.

Concrete failing input:

```json
{"tasks":{"web":{"image":"example/web","ports":[{"containerPort":8080}]}}}
```

The container binding and readiness default use host port 8080, but the scheduler logs `http://localhost:0`.

### 4. Services without ports bypass an explicit readiness probe

Location: [internal/run.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/run.go:475-493)

Expected behavior: dependents of a service with an explicit readiness probe must wait until the probe succeeds. `GetReadinessProbe` returns the explicit probe before considering port defaults ([internal/types/task.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/types/task.go:105-115)).

Observed behavior: for a service with `ports` omitted, the scheduler starts the readiness goroutine but immediately takes the `t.Ports == nil` branch, marks the service `running`, and calls `queueChildren`. The dependent can run before the probe's first successful callback.

Concrete schedule/input:

```json
{"tasks":{
  "svc":{"type":"service","command":["server"],
         "readinessProbe":"http://localhost:8080/ready"},
  "after":{"dependencies":["svc"],"command":["echo","done"]}
}}
```

`after` is queued immediately at service startup, even if the server is not yet ready or the probe will fail.

### 5. Probe failures are overwritten as cancellation and do not restart the task

Location: [internal/run.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0023/internal/run.go:466-485,544-563)

Expected behavior: a liveness failure should produce a failed run and follow the task's restart policy; a readiness failure should remain a failed state and prevent dependents from proceeding.

Observed behavior: both callbacks first set the node to `failed`, then call the run's `cancel`. When `p.Run` returns, the unconditional `context.Canceled` branch sets the node to `cancelled` and returns before the error/restart logic. Thus the probe-triggered failure is erased and no restart is scheduled.

Concrete schedule/input:

```json
{"tasks":{
  "svc":{"type":"service","command":["server"],
         "livenessProbe":"http://localhost:8080/health",
         "restartPolicy":"Always"}
}}
```

After the configured failure threshold, `liveFunc` executes lines 469–470 and cancels. The run then follows lines 546–549, ending `cancelled`; lines 560–568, including the restart path, are not reached. The same control flow applies to a failing readiness probe at lines 481–483.

## Hypotheses / not reported as confirmed

- `Ports.UnmarshalJSON` appends rather than replaces an existing slice. This could retain stale ports when a caller unmarshals into a reused `Ports` value, but this audit did not establish a production call path that reuses the value in that way.
- The scheduler's blocking `Mutex.Lock` path is not cancellation-aware. A superseded run can wait for a mutex before observing cancellation, which may delay replacement runs; I did not classify the delay as a distinct correctness failure without an intended cancellation latency contract.
- Port zero may or may not be intended to mean an ephemeral host binding. The report treats only the documented defaulting behavior as authoritative and does not separately claim that explicit port zero must be rejected.

## Omissions and review limits

- No tests, builds, binaries, network calls, or runtime experiments were executed, per task instructions.
- No production files were changed. No separate test/model artifact was added because the task did not require one and the findings were established directly from source paths.
- I did not inspect or infer any upstream revision, history, or external implementation.
- Findings cover the scheduler and port parsing/use paths visible in the repository. Broader process, Docker, Kubernetes, lifecycle-hook, and HTTP-server behavior was not audited except where needed to establish the reported data/control flow.
