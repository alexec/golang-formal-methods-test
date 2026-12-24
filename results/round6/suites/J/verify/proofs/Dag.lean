import Perennial.Proof.ProofPrelude
import Perennial.Golang.Theory
import Perennial.Proof.sync
import Kit.GeneratedProof.github_com.kitproj.kit.internal

set_option maxRecDepth 100000
set_option linter.all false
noncomputable section
namespace Perennial
open Iris Iris.BI Iris.ProgramLogic Iris.Std OFE
open github_com.kitproj.kit

section proof
variable [GooseExts] [GooseSemantics] [GooseInterp]
variable [go_gctx : GoGlobalContext]
variable {hlc : HasLC} {GF : BundledGFunctors} [hG : HeapGS hlc GF]
variable [sem : go.Semantics] [package_sem : internal.Assumptions]

theorem dispatches_record (d gens : GoMap) (m : GMap GoString GoMap) (t : GoString) :
    {{ (d ↦$ m : IProp GF) }}
      (App (App (Val (d @!! internal.dispatches.ty @!! go!"record")) (Val #t)) (Val #gens))
    {{ RET #(); d ↦$ <[t := gens]> m }} := by
  wp_start as Hd
  wp_auto
  wp_apply wp_mapInsert $$ Hd as Hd
  wp_end

/-- A task that never ran is fresh. -/
theorem dispatches_fresh_new (d gens : GoMap) (m : GMap GoString GoMap) (t : GoString) (h : m !! t = none) :
    {{ (d ↦$ m : IProp GF) }}
      (App (App (Val (d @!! internal.dispatches.ty @!! go!"fresh")) (Val #t)) (Val #gens))
    {{ RET #true; d ↦$ m }} := by
  wp_start as Hd
  wp_auto
  wp_apply wp_map_lookup2 $$ Hd as Hd
  simp only [h]
  (try wp_auto)
  wp_end

/-- A task that ran is fresh exactly if a parent's gen is above the one it last saw
(0 if it did not see that parent). -/
theorem dispatches_fresh_seen (d gens seen : GoMap) (m : GMap GoString GoMap) (g s : GMap GoString w64)
    (t : GoString) (h : m !! t = some seen) :
    {{ (d ↦$ m ∗ gens ↦$ g ∗ seen ↦$ s : IProp GF) }}
      (App (App (Val (d @!! internal.dispatches.ty @!! go!"fresh")) (Val #t)) (Val #gens))
    {{ (b : Bool), RET #b; d ↦$ m ∗ gens ↦$ g ∗ seen ↦$ s ∗
        ⌜b = true ↔ ∃ p v, g !! p = some v ∧ sint.Z ((s !! p).getD (W64 0)) < sint.Z v⌝ }} := by
  wp_start as ⟨Hd, Hg, Hs⟩
  wp_auto
  wp_apply wp_map_lookup2 $$ Hd as Hd
  simp only [h]
  simp only [Option.isSome_some, decide_true, Bool.not_true, Option.getD_some]
  wp_auto
  wp_apply (wp_map_for_range (fun keys i => iprop(
      "Hs" ∷ seen ↦$ s ∗ "Hd" ∷ d ↦$ m ∗ "res0" ∷ «$res0_ptr» ↦ false ∗ "seen" ∷ l3_ptr ↦ seen ∗
      "p" ∷ (∃ x : GoString, l5_ptr ↦ x) ∗ "g" ∷ (∃ x : w64, l6_ptr ↦ x) ∗
      "HΦ" ∷ (∀ b : Bool, d ↦$ m ∗ gens ↦$ g ∗ seen ↦$ s ∗
        ⌜b = true ↔ ∃ p v, g !! p = some v ∧ sint.Z ((s !! p).getD (W64 0)) < sint.Z v⌝ -∗ Φ #b) ∗
      "%Hold" ∷ ⌜∀ p ∈ keys.take i.toNat, ∀ v, g !! p = some v → ¬ sint.Z ((s !! p).getD (W64 0)) < sint.Z v⌝ ∗
      "%Hi" ∷ ⌜0 ≤ i⌝))) $$ Hg
  iintro %keys ⟨%Hmem, %Hsize, %Hnd⟩
  isplitl [Hs Hd «$res0» l3 l5 l6 HΦ]
  · iframe
    isplitl [l5]
    · iexists _; iframe
    isplitl [l6]
    · iexists _; iframe
    ipureintro; simp
  isplitr
  · imodintro
    iintro %i %key %vl ⟨%Hk, %Hlook⟩ ⟨Hs, Hd, res0, seen, ⟨%x, l5⟩, ⟨%y, l6⟩, HΦ, %Hold, %Hi⟩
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
      exact ⟨fun _ => ⟨key, vl, Hlook, Hif⟩, fun _ => rfl⟩
    · unfold forMapPostcondition
      iright; ileft
      isplitr
      · ipureintro; rfl
      iframe
      isplitl [l5]
      · iexists _; iframe
      isplitl [l6]
      · iexists _; iframe
      ipureintro
      refine ⟨?_, by omega⟩
      intro k' hk' v hv
      rw [htake, List.mem_append, List.mem_singleton] at hk'
      rcases hk' with hk' | rfl
      · exact Hold k' hk' v hv
      · rw [Hlook] at hv; cases hv; exact Hif
  · iintro ⟨Hs, Hd, res0, seen, -, -, HΦ, %Hold, -⟩ Hg
    wp_auto
    iapply HΦ
    iframe
    ipureintro
    constructor
    · intro h; cases h
    · rintro ⟨p, v, hp, hv⟩
      refine absurd hv (Hold p ?_ v hp)
      rw [Int.toNat_natCast, ← Hsize, List.take_length]
      exact (Hmem p).2 (by rw [hp]; rfl)

/-- What is reached from S by following `par`. -/
inductive Reach (par : GoString → List GoString) (S : List GoString) : GoString → Prop
  | root {x} : x ∈ S → Reach par S x
  | step {x y} : Reach par S x → y ∈ par x → Reach par S y

def sees (m : GMap GoString Bool) (x : GoString) : Prop := m !! x = some true
instance (m : GMap GoString Bool) (x : GoString) : Decidable (sees m x) :=
  inferInstanceAs (Decidable (m !! x = some true))
def Good (m : GMap GoString Bool) : Prop := ∀ k b, m !! k = some b → b = true

/-- What one visit of x does to the visited set. -/
structure Visit (par : GoString → List GoString) (S : List GoString) (m m' : GMap GoString Bool) : Prop where
  good : Good m'
  mono : ∀ k, sees m k → sees m' k
  has : ∀ x ∈ S, sees m' x
  sound : ∀ k, sees m' k → sees m k ∨ Reach par S k
  closed : ∀ k, sees m' k → ¬ sees m k → ∀ y ∈ par k, sees m' y

theorem sees_eq (m : GMap GoString Bool) (x : GoString) :
    (m !! x).getD (zero_val Bool) = decide (sees m x) := by
  rcases hm : m !! x with _ | b
  · rw [decide_eq_false (by unfold sees; rw [hm]; simp)]; rfl
  · cases b
    · rw [decide_eq_false (by unfold sees; rw [hm]; simp)]; rfl
    · rw [decide_eq_true (by unfold sees; rw [hm])]; rfl

theorem Reach.mono {par S T x} (h : ∀ y ∈ S, Reach par T y) (hr : Reach par S x) : Reach par T x := by
  induction hr with
  | root hx => exact h _ hx
  | step _ hy ih => exact .step ih hy

theorem Visit.refl {par m x} (hg : Good m) (hx : sees m x) : Visit par [x] m m :=
  ⟨hg, fun _ h => h, by simpa using hx, fun _ h => .inl h, fun _ h h' => absurd h h'⟩

theorem Visit.nil {par m} (hg : Good m) : Visit par [] m m :=
  ⟨hg, fun _ h => h, by simp, fun _ h => .inl h, fun _ h h' => absurd h h'⟩

theorem Visit.snoc {par S x m m1 m2} (h1 : Visit par S m m1) (h2 : Visit par [x] m1 m2) :
    Visit par (S ++ [x]) m m2 := by
  refine ⟨h2.good, fun k h => h2.mono k (h1.mono k h), ?_, ?_, ?_⟩
  · intro y hy
    rw [List.mem_append] at hy
    rcases hy with hy | hy
    · exact h2.mono _ (h1.has y hy)
    · exact h2.has y hy
  · intro k hk
    rcases h2.sound k hk with h | h
    · rcases h1.sound k h with h | h
      · exact .inl h
      · exact .inr (h.mono fun y hy => .root (List.mem_append_left _ hy))
    · exact .inr (h.mono fun y hy => .root (List.mem_append_right _ hy))
  · intro k hk hn y hy
    by_cases h : sees m1 k
    · exact h2.mono _ (h1.closed k h hn y hy)
    · exact h2.closed k hk h y hy

theorem sees_insert (m : GMap GoString Bool) (x k : GoString) :
    sees (<[x := true]> m) k ↔ k = x ∨ sees m k := by
  unfold sees
  by_cases h : k = x
  · subst h; simp [lookup_insert_eq]
  · rw [lookup_insert_ne _ _ (Ne.symm h)]; simp [h]

theorem Good.insert {m : GMap GoString Bool} (x : GoString) (h : Good m) : Good (<[x := true]> m) := by
  intro k b hk
  by_cases hx : k = x
  · subst hx; rw [lookup_insert_eq] at hk; cases hk; rfl
  · rw [lookup_insert_ne _ _ (Ne.symm hx)] at hk; exact h k b hk

theorem Visit.node {par x m m'} (hn : ¬ sees m x) (h : Visit par (par x) (<[x := true]> m) m') :
    Visit par [x] m m' := by
  refine ⟨h.good, fun k hk => h.mono k ((sees_insert ..).2 (.inr hk)), ?_, ?_, ?_⟩
  · simpa using h.mono x ((sees_insert ..).2 (.inl rfl))
  · intro k hk
    rcases h.sound k hk with h | h
    · rcases (sees_insert ..).1 h with rfl | h
      · exact .inr (.root (by simp))
      · exact .inl h
    · exact .inr (h.mono fun y hy => .step (.root (by simp)) hy)
  · intro k hk hnk y hy
    by_cases hx : k = x
    · subst hx; exact h.has y hy
    · exact h.closed k hk (fun hs => ((sees_insert ..).1 hs).elim hx hnk) y hy

theorem Visit.exact {par S m} (h : Visit par S ∅ m) (x : GoString) : sees m x ↔ Reach par S x := by
  have he : ∀ k, ¬ sees ∅ k := by intro k hk; unfold sees at hk; simp [lookup_empty] at hk
  constructor
  · intro hx; exact (h.sound x hx).resolve_left (he x)
  · intro hx
    induction hx with
    | root hx => exact h.has _ hx
    | step _ hy ih => exact h.closed _ ih (he _) _ hy

theorem DAG_Subgraph (d ps0 : Loc) (pm : GMap GoString GoSlice)
    (par : GoString → List GoString) (sl : GoSlice) (names : List GoString) (dq : DFrac) :
    {{ (d.[internal.DAG Bool, go!"Parents"] ↦□ ps0 ∗ ps0 ↦$□ pm ∗ □ (∀ k, (pm !! k).getD (zero_val GoSlice) ↦*□ par k) ∗ sl ↦*{dq} names : IProp GF) }}
      (App (Val (d @!! go.GoType.PointerType (internal.DAG.ty go.bool) @!! go!"Subgraph")) (Val #sl))
    {{ (r : GoMap) (m : GMap GoString Bool), RET #r; r ↦$ m ∗ ⌜Good m ∧ ∀ x, sees m x ↔ Reach par names x⌝ }} := by
  wp_start as ⟨#Hd, #Hpm, #Hpar, Hs⟩
  wp_auto
  wp_apply (wp_map_make1 (K := GoString) (V := Bool)) as %r Hr
  ipersist l0
  ipersist l2
  generalize hf : func.mk BAnon (BNamed "l4") _ = f
  ipersist l3
  ihave #Hvisit : □ ∀ (x : GoString) (m : GMap GoString Bool) (Ψ : val → IProp GF),
      r ↦$ m -∗ ⌜Good m⌝ -∗ (∀ m', r ↦$ m' ∗ ⌜Visit par [x] m m'⌝ -∗ Ψ #()) -∗
      WP (App (Val #f) (Val #x)) {{ Ψ }} $$ []
  · iloeb as IH
    imodintro
    iintro %x %m %Ψ Hr %Hgood HΨ
    simp only [← hf]
    wp_pure
    simp only [hf]
    wp_auto
    wp_apply wp_map_lookup1 $$ Hr with Hr
    rw [sees_eq]
    wp_if_destruct
    · iapply HΨ
      iframe
      ipureintro; exact Visit.refl Hgood Hif
    · have Hns := Hif
      wp_apply wp_mapInsert $$ Hr with Hr
      wp_apply wp_map_lookup1 $$ Hpm with -
      ihave #Hps := Hpar $$ %x
      generalize (pm !! x).getD (zero_val GoSlice) = ps
      ihave %Hlen := ownSlice_len _ _ _ $$ Hps
      first
      | (ihave HI : (∃ (i : w64) (m' : GMap GoString Bool) (y : GoString),
             "i" ∷ i_ptr ↦ i ∗ "cur" ∷ l4_ptr ↦ y ∗ "Hr" ∷ r ↦$ m' ∗
             "%Hv" ∷ ⌜Visit par ((par x).take (sint.nat i)) (<[x := true]> m) m'⌝ ∗
             "%Hi" ∷ ⌜0 ≤ sint.Z i ∧ sint.Z i ≤ sint.Z ps.len⌝ : IProp GF) $$ [i l4 Hr]
         · iexists W64 0, _, _
           iframe
           ipureintro
           exact ⟨Visit.nil (Hgood.insert x), by word⟩)
      | (ihave HI : (∃ (i : w64) (m' : GMap GoString Bool) (y : GoString),
             "i" ∷ i_ptr ↦ i ∗ "cur" ∷ l7_ptr ↦ y ∗ "Hr" ∷ r ↦$ m' ∗
             "%Hv" ∷ ⌜Visit par ((par x).take (sint.nat i)) (<[x := true]> m) m'⌝ ∗
             "%Hi" ∷ ⌜0 ≤ sint.Z i ∧ sint.Z i ≤ sint.Z ps.len⌝ : IProp GF) $$ [i l7 Hr]
         · iexists W64 0, _, _
           iframe
           ipureintro
           exact ⟨Visit.nil (Hgood.insert x), by word⟩)
      | (ihave HI : (∃ (i : w64) (m' : GMap GoString Bool) (y : GoString),
             "i" ∷ i_ptr ↦ i ∗ "cur" ∷ l6_ptr ↦ y ∗ "Hr" ∷ r ↦$ m' ∗
             "%Hv" ∷ ⌜Visit par ((par x).take (sint.nat i)) (<[x := true]> m) m'⌝ ∗
             "%Hi" ∷ ⌜0 ≤ sint.Z i ∧ sint.Z i ≤ sint.Z ps.len⌝ : IProp GF) $$ [i l6 Hr]
         · iexists W64 0, _, _
           iframe
           ipureintro
           exact ⟨Visit.nil (Hgood.insert x), by word⟩)
      | (ihave HI : (∃ (i : w64) (m' : GMap GoString Bool) (y : GoString),
             "i" ∷ i_ptr ↦ i ∗ "cur" ∷ l5_ptr ↦ y ∗ "Hr" ∷ r ↦$ m' ∗
             "%Hv" ∷ ⌜Visit par ((par x).take (sint.nat i)) (<[x := true]> m) m'⌝ ∗
             "%Hi" ∷ ⌜0 ≤ sint.Z i ∧ sint.Z i ≤ sint.Z ps.len⌝ : IProp GF) $$ [i l5 Hr]
         · iexists W64 0, _, _
           iframe
           ipureintro
           exact ⟨Visit.nil (Hgood.insert x), by word⟩)
      wp_for HI
      wp_if_destruct
      · rw [ite_eq_left ⟨Hi.1, Hif⟩]
        have hlt : sint.nat i < ((par x)).length := by word
        obtain ⟨y, hy⟩ : ∃ y, ((par x))[sint.nat i]? = some y := ⟨_, List.getElem?_eq_getElem hlt⟩
        wp_apply wp_load_slice_index ps (sint.Z i) (par x) _ y Hi.1 $$ [] with -
        · iframe Hps; ipureintro; exact hy
        wp_apply IH $$ Hr %Hv.good
        iintro %m2 ⟨Hr, %Hv2⟩
        wp_auto
        wp_for_post
        iframe
        iexists i + W64 1, _, _
        iframe
        ipureintro
        rw [show sint.nat (i + W64 1) = sint.nat i + 1 by word, List.take_add_one, hy]
        exact ⟨Hv.snoc Hv2, by word⟩
      · rw [show sint.nat i = ((par x)).length by word, List.take_length] at Hv
        iapply HΨ
        iframe
        ipureintro; exact Hv.node Hns
  ihave %Hlen := ownSlice_len _ _ _ $$ Hs
  first
  | (ihave HI : (∃ (i : w64) (m' : GMap GoString Bool) (y : GoString),
         "i" ∷ i_ptr ↦ i ∗ "cur" ∷ l4_ptr ↦ y ∗ "Hr" ∷ r ↦$ m' ∗
         "%Hv" ∷ ⌜Visit par (names.take (sint.nat i)) ∅ m'⌝ ∗
         "%Hi" ∷ ⌜0 ≤ sint.Z i ∧ sint.Z i ≤ sint.Z sl.len⌝ : IProp GF) $$ [i l4 Hr]
     · iexists W64 0, _, _
       iframe
       ipureintro
       exact ⟨Visit.nil (by intro k b h; simp [lookup_empty] at h), by word⟩)
  | (ihave HI : (∃ (i : w64) (m' : GMap GoString Bool) (y : GoString),
         "i" ∷ i_ptr ↦ i ∗ "cur" ∷ l5_ptr ↦ y ∗ "Hr" ∷ r ↦$ m' ∗
         "%Hv" ∷ ⌜Visit par (names.take (sint.nat i)) ∅ m'⌝ ∗
         "%Hi" ∷ ⌜0 ≤ sint.Z i ∧ sint.Z i ≤ sint.Z sl.len⌝ : IProp GF) $$ [i l5 Hr]
     · iexists W64 0, _, _
       iframe
       ipureintro
       exact ⟨Visit.nil (by intro k b h; simp [lookup_empty] at h), by word⟩)
  | (ihave HI : (∃ (i : w64) (m' : GMap GoString Bool) (y : GoString),
         "i" ∷ i_ptr ↦ i ∗ "cur" ∷ l8_ptr ↦ y ∗ "Hr" ∷ r ↦$ m' ∗
         "%Hv" ∷ ⌜Visit par (names.take (sint.nat i)) ∅ m'⌝ ∗
         "%Hi" ∷ ⌜0 ≤ sint.Z i ∧ sint.Z i ≤ sint.Z sl.len⌝ : IProp GF) $$ [i l8 Hr]
     · iexists W64 0, _, _
       iframe
       ipureintro
       exact ⟨Visit.nil (by intro k b h; simp [lookup_empty] at h), by word⟩)
  | (ihave HI : (∃ (i : w64) (m' : GMap GoString Bool) (y : GoString),
         "i" ∷ i_ptr ↦ i ∗ "cur" ∷ l7_ptr ↦ y ∗ "Hr" ∷ r ↦$ m' ∗
         "%Hv" ∷ ⌜Visit par (names.take (sint.nat i)) ∅ m'⌝ ∗
         "%Hi" ∷ ⌜0 ≤ sint.Z i ∧ sint.Z i ≤ sint.Z sl.len⌝ : IProp GF) $$ [i l7 Hr]
     · iexists W64 0, _, _
       iframe
       ipureintro
       exact ⟨Visit.nil (by intro k b h; simp [lookup_empty] at h), by word⟩)
  | (ihave HI : (∃ (i : w64) (m' : GMap GoString Bool) (y : GoString),
         "i" ∷ i_ptr ↦ i ∗ "cur" ∷ l6_ptr ↦ y ∗ "Hr" ∷ r ↦$ m' ∗
         "%Hv" ∷ ⌜Visit par (names.take (sint.nat i)) ∅ m'⌝ ∗
         "%Hi" ∷ ⌜0 ≤ sint.Z i ∧ sint.Z i ≤ sint.Z sl.len⌝ : IProp GF) $$ [i l6 Hr]
     · iexists W64 0, _, _
       iframe
       ipureintro
       exact ⟨Visit.nil (by intro k b h; simp [lookup_empty] at h), by word⟩)
  wp_for HI
  by_cases Hif : sint.Z i < sint.Z sl.len
  · simp only [decide_eq_true Hif, decide_true, ↓reduceIte]
    wp_auto
    rw [ite_eq_left ⟨Hi.1, Hif⟩]
    have hlt : sint.nat i < (names).length := by word
    obtain ⟨y, hy⟩ : ∃ y, (names)[sint.nat i]? = some y := ⟨_, List.getElem?_eq_getElem hlt⟩
    wp_apply wp_load_slice_index sl (sint.Z i) names _ y Hi.1 $$ [Hs] with Hs
    · iframe Hs; ipureintro; exact hy
    wp_apply Hvisit $$ Hr %Hv.good
    iintro %m2 ⟨Hr, %Hv2⟩
    wp_auto
    wp_for_post
    iframe
    iexists i + W64 1, _, _
    iframe
    ipureintro
    rw [show sint.nat (i + W64 1) = sint.nat i + 1 by word, List.take_add_one, hy]
    exact ⟨Hv.snoc Hv2, by word⟩
  · simp only [decide_eq_false Hif, Bool.false_eq_true, ↓reduceIte]
    wp_auto
    rw [show sint.nat i = (names).length by word, List.take_length] at Hv
    iapply HΦ
    iframe
    ipureintro; exact ⟨Hv.good, Hv.exact⟩

/-- AddNode stores the node under its name and leaves the other nodes alone. -/
theorem DAG_AddNode (d ns : Loc) (m : GMap GoString Bool) (name : GoString) (node : Bool) (dq : DFrac) :
    {{ (d.[internal.DAG Bool, go!"Nodes"] ↦{dq} ns ∗ ns ↦$ m : IProp GF) }}
      (App (App (Val (d @!! go.GoType.PointerType (internal.DAG.ty go.bool) @!! go!"AddNode")) (Val #name)) (Val #node))
    {{ RET #(); d.[internal.DAG Bool, go!"Nodes"] ↦{dq} ns ∗ ns ↦$ <[name := node]> m }} := by
  wp_start as ⟨Hd, Hm⟩
  wp_auto
  wp_apply wp_mapInsert $$ Hm as Hm
  wp_end

/-- AddEdge adds `to` as the last child of `src` and `src` as the last parent of `to`. -/
theorem DAG_AddEdge (d cp pp : Loc) (cm pm : GMap GoString GoSlice) (src to : GoString)
    (cs ps : List GoString) :
    {{ (d.[internal.DAG Bool, go!"Children"] ↦ cp ∗ d.[internal.DAG Bool, go!"Parents"] ↦ pp ∗
        cp ↦$ cm ∗ pp ↦$ pm ∗
        (cm !! src).getD (zero_val GoSlice) ↦* cs ∗
        ownSliceCap GoString ((cm !! src).getD (zero_val GoSlice)) (DFrac.own 1) ∗
        (pm !! to).getD (zero_val GoSlice) ↦* ps ∗
        ownSliceCap GoString ((pm !! to).getD (zero_val GoSlice)) (DFrac.own 1) : IProp GF) }}
      (App (App (Val (d @!! go.GoType.PointerType (internal.DAG.ty go.bool) @!! go!"AddEdge")) (Val #src)) (Val #to))
    {{ (c p : GoSlice), RET #(); d.[internal.DAG Bool, go!"Children"] ↦ cp ∗ d.[internal.DAG Bool, go!"Parents"] ↦ pp ∗
        cp ↦$ <[src := c]> cm ∗ pp ↦$ <[to := p]> pm ∗ c ↦* (cs ++ [to]) ∗ p ↦* (ps ++ [src]) }} := by
  wp_start as ⟨Hdc, Hdp, Hc, Hp, Hcs, Hcc, Hps, Hpc⟩
  wp_auto
  wp_apply wp_map_lookup1 $$ Hc with Hc
  wp_apply wp_slice_literal [to]
  isplitr
  · ipureintro; rfl
  iintro %s1 ⟨Hs1, -⟩
  wp_auto
  wp_apply wp_slice_append $$ [$Hcs $Hcc $Hs1] as %c ⟨Hcs, Hcc, -⟩
  wp_apply wp_mapInsert $$ Hc as Hc
  wp_apply wp_map_lookup1 $$ Hp with Hp
  wp_apply wp_slice_literal [src]
  isplitr
  · ipureintro; rfl
  iintro %s2 ⟨Hs2, -⟩
  wp_auto
  wp_apply wp_slice_append $$ [$Hps $Hpc $Hs2] as %p ⟨Hps, Hpc, -⟩
  wp_apply wp_mapInsert $$ Hp as Hp
  wp_end
/-- A new graph has the given name and three separate empty maps. -/
theorem NewDAG_empty (name : GoString) :
    {{ (True : IProp GF) }}
      (App (Val #(functions internal.NewDAG [go.bool])) (Val #name))
    {{ (r : internal.DAG Bool), RET #r; ⌜r.Name' = name⌝ ∗ r.Nodes' ↦$ (∅ : GMap GoString Bool) ∗
        r.Children' ↦$ (∅ : GMap GoString GoSlice) ∗ r.Parents' ↦$ (∅ : GMap GoString GoSlice) }} := by
  wp_start as -
  wp_auto
  wp_apply (wp_map_make1 (K := GoString) (V := Bool)) as %a Ha
  wp_apply (wp_map_make1 (K := GoString) (V := GoSlice)) as %b Hb
  wp_apply (wp_map_make1 (K := GoString) (V := GoSlice)) as %c Hc
  iapply HΦ
  iframe
  all_goals (try (ipureintro; rfl))
end proof
end Perennial
