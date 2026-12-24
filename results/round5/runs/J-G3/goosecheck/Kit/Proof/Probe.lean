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

theorem wp_Debounce (a b : Bool) :
    {{ (True : IProp GF) }}
      (App (App (Val (@! Debounce)) (Val #a)) (Val #b))
    {{ RET #(!b); True }} := by
  wp_start as _
  wp_auto
  cases b <;> wp_auto <;> simp only [Bool.not_false, Bool.not_true] <;> wp_end

theorem wp_PortOfInt (i : w64) :
    {{ (True : IProp GF) }}
      (App (Val (@! PortOfInt)) (Val #i))
    {{ (r : w16), RET #r; ⌜uint.Z r = uint.Z i % 65536⌝ }} := by
  wp_start as _
  wp_auto
  wp_end
  ipureintro
  word

/-- After a poll, `Step` reports readiness (1) iff the count of consecutive
successes is now exactly the threshold. -/
theorem wp_Step (su fa st ft : w64) (ok : Bool) :
    {{ (True : IProp GF) }}
      (App (App (App (App (App (Val (@! Step)) (Val #su)) (Val #fa)) (Val #ok)) (Val #st)) (Val #ft))
    {{ RET (PairV (PairV #(if ok then su + W64 1 else W64 0) #(if ok then W64 0 else fa + W64 1))
        #(if (if ok then su + W64 1 else W64 0) = st then W64 1
          else if (if ok then W64 0 else fa + W64 1) = ft then W64 2 else W64 0)); True }} := by
  wp_start as _
  wp_auto
  cases ok <;> wp_auto <;> simp only [Bool.false_eq_true, ↓reduceIte] <;>
    (wp_if_destruct
     · try simp only [*, ↓reduceIte]
       try wp_end
     · wp_if_destruct
       · try simp only [*, ↓reduceIte]
         try wp_end
       · try simp only [*, ↓reduceIte]
         try wp_end)

/-- Default thresholds (1, 20): one failed poll between two good ones makes
callback(true), and so queueChildren, run twice. -/
theorem wp_Blip_default :
    {{ (True : IProp GF) }}
      (App (App (Val (@! Blip)) (Val #(W64 1))) (Val #(W64 20)))
    {{ RET #(W64 2); True }} := by
  wp_start as _
  wp_auto
  wp_apply wp_Step
  wp_apply wp_Step
  wp_apply wp_Step
  rw [show W64 0 + W64 1 + W64 1 = W64 2 by word]
  wp_end

end proof
end kitcheck.probe
end Perennial
