import Perennial.Proof.ProofPrelude
import Perennial.Golang.Theory
import Kit.GeneratedProof.kitcheck.dispatch

noncomputable section
namespace Perennial
open Iris Iris.BI Iris.ProgramLogic Iris.Std OFE map
namespace kitcheck.dispatch

section proof
variable [GooseExts] [GooseSemantics] [GooseInterp]
variable [go_gctx : GoGlobalContext]
variable {hlc : HasLC} {GF : BundledGFunctors} [hG : HeapGS hlc GF]
variable [sem_fn : GoSemanticsFunctions] [sem : go.PreSemantics]
variable [package_sem : kitcheck.dispatch.Assumptions]

/-- Some parent has a gen greater than the recorded one. -/
def newer (G S : GMap GoString w64) : Prop :=
  ∃ p g, G !! p = some g ∧ sint.Z ((S !! p).getD (zero_val w64)) < sint.Z g

theorem wp_fresh_first (d pg : Loc) (task : GoString) (D : GMap GoString Loc)
    (h : D !! task = none) :
    {{ (d ↦$ D : IProp GF) }}
      (App (App (Val (d @!! dispatches.ty @!! go!"fresh")) (Val #task)) (Val #pg))
    {{ RET #true; d ↦$ D }} := by
  wp_start as Hd
  wp_auto
  wp_apply wp_map_lookup2 $$ Hd with Hd
  simp only [h, Option.isSome_none, Bool.false_eq_true, decide_false, Option.getD_none]
  wp_auto
  iapply HΦ $$ Hd

theorem wp_fresh (d pg sl : Loc) (task : GoString) (D : GMap GoString Loc)
    (G S : GMap GoString w64) (h : D !! task = some sl) :
    {{ (d ↦$ D : IProp GF) ∗ pg ↦$ G ∗ sl ↦$ S }}
      (App (App (Val (d @!! dispatches.ty @!! go!"fresh")) (Val #task)) (Val #pg))
    {{ (b : Bool), RET #b; ⌜b = true ↔ newer G S⌝ ∗ d ↦$ D ∗ pg ↦$ G ∗ sl ↦$ S }} := by
  wp_start as ⟨Hd, Hg, Hs⟩
  wp_auto
  wp_apply wp_map_lookup2 $$ Hd with Hd
  simp only [h, Option.isSome_some, _root_.decide_true, Option.getD_some]
  wp_auto
  wp_apply (wp_map_for_range (fun keys i => iprop(
      "seen" ∷ seen_ptr ↦ sl ∗ "Hs" ∷ sl ↦$ S ∗ "Hd" ∷ d ↦$ D ∗ "res0" ∷ «$res0_ptr» ↦ false ∗
      "parent" ∷ (∃ kv : GoString, parent_ptr ↦ kv) ∗ "gen" ∷ (∃ vv : w64, gen_ptr ↦ vv) ∗
      "HΦ" ∷ (∀ b : Bool, ⌜b = true ↔ newer G S⌝ ∗ d ↦$ D ∗ pg ↦$ G ∗ sl ↦$ S -∗ Φ #b) ∗
      "%Hag" ∷ ⌜∀ key ∈ keys.take i.toNat, ∀ g, G !! key = some g → ¬ sint.Z ((S !! key).getD (zero_val w64)) < sint.Z g⌝ ∗
      "%Hi" ∷ ⌜0 ≤ i⌝))) $$ Hg
  iintro %keys ⟨%Hmem, %Hsize, %Hnd⟩
  isplitl [seen Hs Hd «$res0» parent gen HΦ]
  · iframe
    isplitl [parent]
    · iexists _; iframe
    isplitl [gen]
    · iexists _; iframe
    ipureintro; simp
  isplitr
  · imodintro
    iintro %i %key %vl ⟨%Hk, %Hlook⟩ ⟨seen, Hs, Hd, res0, ⟨%kv, parent⟩, ⟨%vv, gen⟩, HΦ, %Hag, %Hi⟩
    wp_auto
    wp_apply wp_map_lookup1 $$ Hs with Hs
    have htake : keys.take (i + 1).toNat = keys.take i.toNat ++ [key] := by
      rw [show (i + 1).toNat = i.toNat + 1 by omega, List.take_add_one, Hk]; rfl
    wp_if_destruct
    · unfold forMapPostcondition
      iright; iright; iright; ileft
      iexists #()
      isplitr
      · ipureintro; rfl
      iintro Hg
      wp_auto
      iapply HΦ
      iframe
      ipureintro
      exact ⟨fun _ => ⟨key, vl, Hlook, by simpa using Hif⟩, fun _ => rfl⟩
    · unfold forMapPostcondition
      iright; ileft
      isplitr
      · ipureintro; rfl
      iframe
      isplitl [parent]
      · iexists _; iframe
      isplitl [gen]
      · iexists _; iframe
      ipureintro
      refine ⟨?_, by omega⟩
      intro k' hk' g hg
      rw [htake, List.mem_append, List.mem_singleton] at hk'
      rcases hk' with hk' | rfl
      · exact Hag k' hk' g hg
      · rw [Hlook] at hg; cases hg; simpa using Hif
  · iintro ⟨seen, Hs, Hd, res0, parent, gen, HΦ, %Hag, %Hi⟩ Hg
    wp_auto
    iapply HΦ
    iframe
    ipureintro
    constructor
    · intro h; cases h
    · rintro ⟨p, g, hg, hlt⟩
      refine absurd hlt (Hag p ?_ g hg)
      rw [show ((GMap.size G : Int)).toNat = keys.length by omega, List.take_length]
      exact (Hmem p).2 (by rw [hg]; rfl)

/-- The double start. Parents a and b both finish once. The main loop handles
the child event of a after b set "succeeded" (so b does not block) but before
b ran nextGen (gen 0), and records {a:1, b:0}. Then the child event of b, in
the same round, is still fresh. -/
theorem double_start :
    newer (<[go!"a" := W64 1]> {[go!"b" := W64 1]}) (<[go!"a" := W64 1]> {[go!"b" := W64 0]}) := by
  have hne : (go!"a" : GoString) ≠ go!"b" := by decide
  refine ⟨go!"b", W64 1, ?_, ?_⟩
  · rw [lookup_insert_ne _ _ hne]; simp
  · rw [lookup_insert_ne _ _ hne]; simp

end proof
end kitcheck.dispatch
end Perennial
