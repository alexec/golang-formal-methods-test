/-
Proofs of the contracts of package envvar.

go2lean made this file. `go2lean gen` adds a proof for each new
function; it does not change the proofs that are here.
-/
import internal.verified.envvar.envvar_gen

open Go2Lean Std.WP

namespace internal.verified.envvar

theorem IndexEq.correct : IndexEq.spec := by
  intro s
  vcgen [IndexEq]
  all_goals try go_auto
  case vc18 =>
    rename_i hinv _ hlt b heq hne
    go_norm
    obtain ⟨hm, ⟨h0, h1⟩, hall⟩ := hinv
    have hs : ∀ j : Int, 0 ≤ j ∧ j < i.toInt + 1 → ¬((s.data[j.toNat]!.toNat : Int) = 61) := by
      intro j hj
      by_cases h : j < i.toInt
      · exact hall j ⟨hj.1, h⟩
      · have hji : j = i.toInt := by omega
        subst hji
        rw [← heq]
        intro hc
        apply hne
        apply UInt8.toNat_inj.mp
        show b.toNat = 61
        omega
    refine ⟨by omega, ⟨by omega, by omega⟩, ?_⟩
    exact hs
go_spec IndexEq.correct

end internal.verified.envvar
