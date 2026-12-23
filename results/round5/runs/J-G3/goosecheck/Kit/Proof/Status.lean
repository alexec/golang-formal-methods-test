import Perennial.Proof.ProofPrelude
import Perennial.Golang.Theory
import Kit.GeneratedProof.kitcheck.status

noncomputable section
namespace Perennial
open Iris Iris.BI Iris.ProgramLogic Iris.Std OFE
namespace kitcheck.status

section proof
variable [GooseExts] [GooseSemantics] [GooseInterp]
variable [go_gctx : GoGlobalContext]
variable {hlc : HasLC} {GF : BundledGFunctors} [hG : HeapGS hlc GF]
variable [sem_fn : GoSemanticsFunctions] [sem : go.PreSemantics]
variable [package_sem : kitcheck.status.Assumptions]

theorem wp_Blocked (p : GoString) (j : Bool) :
    {{ (True : IProp GF) }}
      (App (App (Val (@! Blocked)) (Val #p)) (Val #j))
    {{ RET #(if p = go!"running" ∨ p = go!"stalled" then j else decide (¬ (p = go!"succeeded" ∨ p = go!"skipped"))); True }} := by
  wp_start as _
  wp_auto
  by_cases h1 : p = go!"running"
  · subst h1; wp_auto; simp; wp_end
  by_cases h2 : p = go!"stalled"
  · subst h2; wp_auto; simp; wp_end
  by_cases h3 : p = go!"succeeded"
  · subst h3; wp_auto; simp; wp_end
  by_cases h4 : p = go!"skipped"
  · subst h4; wp_auto; simp; wp_end
  repeat (first | rw [decide_eq_false h1] | rw [decide_eq_false h2] | rw [decide_eq_false h3] | rw [decide_eq_false h4] | wp_auto)
  simp only [h1, h2, h3, h4, or_self, ↓reduceIte, not_false_eq_true, decide_true]
  wp_end

/-- What the code does: a service that is still "starting" stops blocking its
children as soon as its stall timer fires. -/
theorem wp_stall_unblocks_starting_service :
    {{ (True : IProp GF) }}
      (App (App (Val (@! BlockedAfterStall)) (Val #(go!"starting"))) (Val #false))
    {{ RET #false; True }} := by
  wp_start as _
  wp_auto
  wp_func_call
  wp_call
  wp_auto
  wp_apply wp_Blocked
  try simp
  wp_end

/-- Before the stall timer fires the same service blocks. -/
theorem wp_starting_service_blocks :
    {{ (True : IProp GF) }}
      (App (App (Val (@! Blocked)) (Val #(go!"starting"))) (Val #false))
    {{ RET #true; True }} := by
  iintro %Φ _ HΦ
  wp_apply wp_Blocked
  try simp
  wp_end

end proof
end kitcheck.status
end Perennial
