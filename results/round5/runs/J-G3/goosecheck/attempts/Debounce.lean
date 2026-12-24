import Perennial.Proof.ProofPrelude
import Perennial.Golang.Theory
import Kit.GeneratedProof.kitcheck.probe

noncomputable section
namespace Perennial
open Iris Iris.BI Iris.ProgramLogic Iris.Std OFE
namespace kitcheck.probe

section proof
variable [GooseExts] [GooseSemantics] [GooseInterp]
variable [go_gctx : GoGlobalContext]
variable {hlc : HasLC} {GF : BundledGFunctors} [hG : HeapGS hlc GF]
variable [sem_fn : GoSemanticsFunctions] [sem : go.PreSemantics]
variable [package_sem : kitcheck.probe.Assumptions]

/-- INTENDED: if either write is to a source, a re-run is queued. -/
theorem wp_Debounce_intended (a b : Bool) :
    {{ (True : IProp GF) }}
      (App (App (Val (@! Debounce)) (Val #a)) (Val #b))
    {{ RET #(Bool.or (!a) (!b)); True }} := by
  wp_start as _
  wp_auto
  cases a <;> cases b <;> wp_auto <;> simp only [Bool.not_false, Bool.not_true, Bool.or_false, Bool.or_true, Bool.false_or, Bool.true_or, Bool.or_self, Bool.or] <;> wp_end

end proof
end kitcheck.probe
end Perennial
