/-
Proofs of the contracts of package phase.

go2lean made this file. `go2lean gen` adds a proof for each new
function; it does not change the proofs that are here.
-/
import internal.verified.phase.phase_gen

open Go2Lean Std.WP

namespace internal.verified.phase

theorem Blocked.correct : Blocked.spec := by
  intro phase isJob
  go_verify [Blocked]
go_spec Blocked.correct

end internal.verified.phase
