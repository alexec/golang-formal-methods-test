/-
Proofs of the contracts of package pure.

go2lean made this file. `go2lean gen` adds a proof for each new
function; it does not change the proofs that are here.
-/
import audit.pure.pure_gen

open Go2Lean Std.WP

namespace audit.pure

theorem PortFromInt.correct : PortFromInt.spec := by
  intro i
  go_verify [PortFromInt]
go_spec PortFromInt.correct

theorem PrintedPort.correct : PrintedPort.spec := by
  intro p
  go_verify [PrintedPort]
go_spec PrintedPort.correct

theorem ParsePort.correct : ParsePort.spec := by
  intro s
  go_verify [ParsePort]
go_spec ParsePort.correct

theorem Blocked.correct : Blocked.spec := by
  intro phase isJob
  go_verify [Blocked]
go_spec Blocked.correct

theorem StalledThenBlocked.correct : StalledThenBlocked.spec := by
  intro phase isJob
  go_verify [StalledThenBlocked]
go_spec StalledThenBlocked.correct

theorem RemovedFromPending.correct : RemovedFromPending.spec := by
  intro phase service policy
  go_verify [RemovedFromPending]
go_spec RemovedFromPending.correct

theorem ReadyCalls.correct : ReadyCalls.spec := by
  intro results success failure
  go_verify [ReadyCalls]
go_spec ReadyCalls.correct

theorem SetLabel.correct : SetLabel.spec := by
  intro matchLabels name
  go_verify [SetLabel]
go_spec SetLabel.correct

theorem FinalPhase.correct : FinalPhase.spec := by
  intro probeFailed runErr policy
  go_verify [FinalPhase]
go_spec FinalPhase.correct

theorem Debounce.correct : Debounce.spec := by
  intro firstIsTarget secondIsTarget
  go_verify [Debounce]
go_spec Debounce.correct

theorem LastLine.correct : LastLine.spec := by
  intro p
  go_verify [LastLine]
go_spec LastLine.correct

theorem ReadyWithoutPorts.correct : ReadyWithoutPorts.spec := by
  intro hasPorts hasProbe
  go_verify [ReadyWithoutPorts]
go_spec ReadyWithoutPorts.correct

end audit.pure
