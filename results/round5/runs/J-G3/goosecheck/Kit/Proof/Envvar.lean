import Perennial.Proof.ProofPrelude
import Perennial.Golang.Theory
import Kit.GeneratedProof.kitcheck.envvar

noncomputable section
namespace Perennial
open Iris Iris.BI Iris.ProgramLogic Iris.Std OFE
namespace kitcheck.envvar

section proof
variable [GooseExts] [GooseSemantics] [GooseInterp]
variable [go_gctx : GoGlobalContext]
variable {hlc : HasLC} {GF : BundledGFunctors} [hG : HeapGS hlc GF]
variable [sem : go.Semantics]
variable [package_sem : kitcheck.envvar.Assumptions]

/-- IndexEq returns the first index of '=' (61), or -1 if there is none. -/
theorem wp_IndexEq (s : GoString) :
    {{ (True : IProp GF) }}
      (App (Val (@! IndexEq)) (Val #s))
    {{ (r : w64), RET #r; ⌜(r = W64 (-1) ∧ ∀ k : Nat, s[k]? ≠ some (W8 61)) ∨
        (∃ j : Nat, r = W64 (j : Int) ∧ s[j]? = some (W8 61) ∧ ∀ k < j, s[k]? ≠ some (W8 61))⌝ }} := by
  wp_start as Htriv
  wp_auto
  ihave HI : (∃ (j : Nat), "i" ∷ i_ptr ↦ W64 (j : Int) ∗
      "%Hj" ∷ ⌜j ≤ s.length ∧ ∀ k < j, s[k]? ≠ some (W8 61)⌝ : IProp GF) $$ [i]
  · iexists 0
    iframe i
    ipureintro; exact ⟨Nat.zero_le _, fun k hk => absurd hk (Nat.not_lt_zero _)⟩
  wp_for HI
  wp_apply github_com.mit_pdos.perennial.goose.model.strings.wp_string_len as %Hl
  wp_if_destruct
  · have Hjl : j < s.length := by have := Hj.1; clear Hj; revert Hif; word
    have Hk : sint.nat (W64 (j : Int)) = j := by clear Hj; word
    have Hk0 : 0 ≤ sint.Z (W64 (j : Int)) := by clear Hj; word
    obtain ⟨b, Hb⟩ : ∃ b, s[j]? = some b := ⟨_, List.getElem?_eq_getElem Hjl⟩
    try wp_auto
    simp only [Hk, Hk0, ↓reduceIte, Hb]
    try wp_auto
    by_cases hb : b = W8 61
    · subst hb
      simp only [_root_.decide_true, Bool.not_true, intoVal_eq_iff, _root_.decide_true, _root_.decide_false, reduceCtorEq, Bool.false_eq_true, ↓reduceIte]
      wp_auto
      wp_apply github_com.mit_pdos.perennial.goose.model.strings.wp_string_len as %Hl2
      rw [decide_eq_false (show ¬ (W64 (j : Int) = W64 (s.length : Int)) by clear Hj; word)]
      wp_auto
      wp_end
      ipureintro
      exact Or.inr ⟨j, rfl, Hb, Hj.2⟩
    · simp only [decide_eq_false hb, Bool.not_false, intoVal_eq_iff, _root_.decide_true, _root_.decide_false, reduceCtorEq, ↓reduceIte]
      wp_auto
      wp_for_post
      iframe
      iexists j + 1
      isplitl
      · rw [show W64 (((j + 1 : Nat) : Int)) = W64 (j : Int) + W64 1 by word]
        iexact i
      ipureintro
      refine ⟨by omega, fun k hk => ?_⟩
      rcases Nat.lt_succ_iff_lt_or_eq.mp hk with hk | rfl
      · exact Hj.2 k hk
      · rw [Hb]; intro h; exact hb (Option.some.inj h)
  · have Hjl : j = s.length := by have := Hj.1; clear Hj; revert Hif; word
    wp_apply github_com.mit_pdos.perennial.goose.model.strings.wp_string_len as %Hl2
    rw [decide_eq_true (show W64 (j : Int) = W64 (s.length : Int) by rw [Hjl])]
    wp_auto
    wp_end
    ipureintro
    refine Or.inl ⟨by word, fun k => ?_⟩
    rcases Nat.lt_or_ge k s.length with hk | hk
    · exact Hj.2 k (by omega)
    · simp [List.getElem?_eq_none hk]

end proof
end kitcheck.envvar
end Perennial
