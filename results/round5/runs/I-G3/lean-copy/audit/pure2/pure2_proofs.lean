/-
Proofs of the contracts of package pure2.

go2lean made this file. `go2lean gen` adds a proof for each new
function; it does not change the proofs that are here.
-/
import audit.pure2.pure2_gen

open Go2Lean Std.WP

namespace audit.pure2

theorem GetType.correct : GetType.spec := by
  intro t
  go_verify [GetType]
go_spec GetType.correct

theorem RunningBlocks.correct : RunningBlocks.spec := by
  intro typ
  go_verify [RunningBlocks]
go_spec RunningBlocks.correct

theorem Failure.correct : Failure.spec := by
  intro threshold
  go_verify [Failure]
go_spec Failure.correct

theorem PeriodSeconds.correct : PeriodSeconds.spec := by
  intro ms
  go_verify [PeriodSeconds]
go_spec PeriodSeconds.correct

end audit.pure2
