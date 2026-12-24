/-
Proofs of the contracts of package types.

go2lean made this file. `go2lean gen` adds a proof for each new
function; it does not change the proofs that are here.
-/
import internal.types.types_gen
import internal.verified.envvar.envvar_proofs

open Go2Lean Std.WP

namespace internal.types

theorem EnvVar.String.correct : EnvVar.String.spec := by
  intro v
  go_verify [EnvVar.String]
go_spec EnvVar.String.correct

theorem EnvVar.Unstring.correct : EnvVar.Unstring.spec := by
  intro v s
  go_verify [EnvVar.Unstring]
go_spec EnvVar.Unstring.correct

theorem EnvVars.Environ.correct : EnvVars.Environ.spec := by
  intro v
  go_verify [EnvVars.Environ]
go_spec EnvVars.Environ.correct

theorem HTTPGetAction.GetProto.correct : HTTPGetAction.GetProto.spec := by
  intro a
  go_verify [HTTPGetAction.GetProto]
go_spec HTTPGetAction.GetProto.correct

theorem HTTPGetAction.URL.correct : HTTPGetAction.URL.spec := by
  intro a
  go_verify [HTTPGetAction.URL]
go_spec HTTPGetAction.URL.correct

theorem HTTPGetAction.Unstring.correct : HTTPGetAction.Unstring.spec := by
  intro a s
  go_verify [HTTPGetAction.Unstring]
go_spec HTTPGetAction.Unstring.correct

theorem HTTPGetAction.GetPort.correct : HTTPGetAction.GetPort.spec := by
  intro a
  go_verify [HTTPGetAction.GetPort]
go_spec HTTPGetAction.GetPort.correct

theorem HTTPGetAction.GetURL.correct : HTTPGetAction.GetURL.spec := by
  intro a
  go_verify [HTTPGetAction.GetURL]
go_spec HTTPGetAction.GetURL.correct

theorem Lifecycle.GetOnSuccess.correct : Lifecycle.GetOnSuccess.spec := by
  intro l
  go_verify [Lifecycle.GetOnSuccess]
go_spec Lifecycle.GetOnSuccess.correct

theorem Lifecycle.GetOnFailure.correct : Lifecycle.GetOnFailure.spec := by
  intro l
  go_verify [Lifecycle.GetOnFailure]
go_spec Lifecycle.GetOnFailure.correct

theorem Port.Unstring.correct : Port.Unstring.spec := by
  intro p s
  go_verify [Port.Unstring]
go_spec Port.Unstring.correct

theorem Port.GetHostPort.correct : Port.GetHostPort.spec := by
  intro p
  go_verify [Port.GetHostPort]
go_spec Port.GetHostPort.correct

theorem Port.String.correct : Port.String.spec := by
  intro p
  go_verify [Port.String]
go_spec Port.String.correct

theorem Ports.Len.correct : Ports.Len.spec := by
  intro p
  go_verify [Ports.Len]
go_spec Ports.Len.correct

theorem Ports.Less.correct : Ports.Less.spec := by
  intro p i j
  go_verify [Ports.Less]
go_spec Ports.Less.correct

theorem Ports.Swap.correct : Ports.Swap.spec := by
  intro p i j
  go_verify [Ports.Swap]
go_spec Ports.Swap.correct

theorem Ports.Map.correct : Ports.Map.spec := by
  intro p
  go_verify [Ports.Map]
go_spec Ports.Map.correct

theorem parsePort.correct : parsePort.spec := by
  intro s
  go_verify [parsePort]
go_spec parsePort.correct

theorem TCPSocketAction.URL.correct : TCPSocketAction.URL.spec := by
  intro a
  go_verify [TCPSocketAction.URL]
go_spec TCPSocketAction.URL.correct

theorem Probe.GetPeriod.correct : Probe.GetPeriod.spec := by
  intro p
  go_verify [Probe.GetPeriod]
go_spec Probe.GetPeriod.correct

theorem Probe.GetInitialDelay.correct : Probe.GetInitialDelay.spec := by
  intro p
  go_verify [Probe.GetInitialDelay]
go_spec Probe.GetInitialDelay.correct

theorem Probe.GetSuccessThreshold.correct : Probe.GetSuccessThreshold.spec := by
  intro p
  go_verify [Probe.GetSuccessThreshold]
go_spec Probe.GetSuccessThreshold.correct

theorem Probe.GetFailureThreshold.correct : Probe.GetFailureThreshold.spec := by
  intro p
  go_verify [Probe.GetFailureThreshold]
go_spec Probe.GetFailureThreshold.correct

theorem Spec.GetTerminationGracePeriod.correct : Spec.GetTerminationGracePeriod.spec := by
  intro s
  go_verify [Spec.GetTerminationGracePeriod]
go_spec Spec.GetTerminationGracePeriod.correct

theorem Strings.String.correct : Strings.String.spec := by
  intro p
  go_verify [Strings.String]
go_spec Strings.String.correct

theorem Task.HasMutex.correct : Task.HasMutex.spec := by
  intro t
  go_verify [Task.HasMutex]
go_spec Task.HasMutex.correct

theorem Task.Validate.correct : Task.Validate.spec := by
  intro t
  go_verify [Task.Validate]
go_spec Task.Validate.correct

theorem Task.GetHostPorts.correct : Task.GetHostPorts.spec := by
  intro t
  go_verify [Task.GetHostPorts]
go_spec Task.GetHostPorts.correct

theorem Task.GetReadinessProbe.correct : Task.GetReadinessProbe.spec := by
  intro t
  go_verify [Task.GetReadinessProbe]
go_spec Task.GetReadinessProbe.correct

theorem Task.GetLivenessProbe.correct : Task.GetLivenessProbe.spec := by
  intro t
  go_verify [Task.GetLivenessProbe]
go_spec Task.GetLivenessProbe.correct

theorem Task.GetType.correct : Task.GetType.spec := by
  intro t
  go_verify [Task.GetType]
go_spec Task.GetType.correct

theorem Task.GetRestartPolicy.correct : Task.GetRestartPolicy.spec := by
  intro t
  go_verify [Task.GetRestartPolicy]
go_spec Task.GetRestartPolicy.correct

theorem Task.GetCommand.correct : Task.GetCommand.spec := by
  intro t
  go_verify [Task.GetCommand]
go_spec Task.GetCommand.correct

theorem Task.GetStalledTimeout.correct : Task.GetStalledTimeout.spec := by
  intro t
  go_verify [Task.GetStalledTimeout]
go_spec Task.GetStalledTimeout.correct

theorem Task.GetOnSuccess.correct : Task.GetOnSuccess.spec := by
  intro t
  go_verify [Task.GetOnSuccess]
go_spec Task.GetOnSuccess.correct

theorem Task.GetOnFailure.correct : Task.GetOnFailure.spec := by
  intro t
  go_verify [Task.GetOnFailure]
go_spec Task.GetOnFailure.correct

end internal.types
