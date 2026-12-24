import Perennial.Proof.ProofPrelude
import Perennial.Golang.Theory
import Kit.GeneratedProof.kitcheck.hook

noncomputable section
namespace Perennial
open Iris Iris.BI Iris.ProgramLogic Iris.Std OFE
namespace kitcheck.hook

section proof
variable [GooseExts] [GooseSemantics] [GooseInterp]
variable [go_gctx : GoGlobalContext]
variable {hlc : HasLC} {GF : BundledGFunctors} [hG : HeapGS hlc GF]
variable [sem_fn : GoSemanticsFunctions] [sem : go.PreSemantics]
variable [package_sem : kitcheck.hook.Assumptions]

theorem wp_ForTask (failed : Bool) (s f : GoString) :
    {{ (True : IProp GF) }}
      (App (App (App (Val (@! ForTask)) (Val #failed)) (Val #s)) (Val #f))
    {{ RET #(if failed then f else s); True }} := by
  wp_start as _
  wp_auto
  cases failed <;> wp_auto <;> simp only [Bool.false_eq_true, ↓reduceIte] <;> wp_end

theorem wp_ForGraph (failed completed : Bool) (s f : GoString) :
    {{ (True : IProp GF) }}
      (App (App (App (App (Val (@! ForGraph)) (Val #failed)) (Val #completed)) (Val #s)) (Val #f))
    {{ RET #(if failed then f else if completed then s else go!""); True }} := by
  wp_start as _
  wp_auto
  cases failed <;> cases completed <;> wp_auto <;> simp only [Bool.false_eq_true, ↓reduceIte] <;> wp_end

end proof
end kitcheck.hook
end Perennial
