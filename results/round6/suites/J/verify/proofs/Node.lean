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

/- Steps through a method of TaskNode: `Hl` is the lock, `Hvs` the update of R
that the method makes at its one critical section. -/
set_option hygiene false in
macro "node_open" : tactic => `(tactic|
  icases HP with ⟨%ph, %m, %c, %g, Hph, Hm, Hc, Hg, HR⟩)
set_option hygiene false in
macro "nsteps" : tactic => `(tactic|
  repeat' (first
    | wp_auto
    | wp_apply wp_with_defer as %defer Hdefer
    | (wp_apply sync.RWMutex.wp_Lock $$ [Hl] as ⟨Hlocked, HP⟩; · iframe)
    | (wp_apply sync.RWMutex.wp_RLock $$ [Hl] as ⟨Hlocked, HP⟩; · iframe)
    | node_open))
set_option hygiene false in
macro "msteps" : tactic => `(tactic|
  repeat' (first
    | wp_auto
    | wp_if_destruct
    | (wp_apply wp_Unspecified as %r _)
    | (wp_func_call; wp_call)))
set_option hygiene false in
macro "relock" : tactic => `(tactic|
  ((first
     | wp_apply sync.RWMutex.wp_Unlock $$ [Hlocked Hph Hm Hc Hg HR] as Hl
     | wp_apply sync.RWMutex.wp_RUnlock $$ [Hlocked Hph Hm Hc Hg HR] as Hl)
   · iframe; try (inext; iexists _, _, _, _; iframe)))

section proof
variable [GooseExts] [GooseSemantics] [GooseInterp]
variable [go_gctx : GoGlobalContext]
variable {hlc : HasLC} {GF : BundledGFunctors} [hG : HeapGS hlc GF]
variable [sem : go.Semantics] [sync_sem : sync.Assumptions] [package_sem : internal.Assumptions]

/-- What `status` guards: a fraction of the four fields, and a predicate R of their values. -/
def nodeP (n : Loc) (R : Qp → GoString → GoString → GoFunc → w64 → IProp GF) (q : Qp) : IProp GF :=
  iprop(∃ (ph m : GoString) (c : GoFunc) (g : w64),
    n.[internal.TaskNode, go!"Phase"] ↦{DFrac.own q} ph ∗ n.[internal.TaskNode, go!"Message"] ↦{DFrac.own q} m ∗
    n.[internal.TaskNode, go!"cancel"] ↦{DFrac.own q} c ∗ n.[internal.TaskNode, go!"gen"] ↦{DFrac.own q} g ∗
    R q ph m c g)

/-- The right to lock `status`, which guards the four fields. -/
abbrev nodeLock (n : Loc) (R : Qp → GoString → GoString → GoFunc → w64 → IProp GF) : IProp GF :=
  sync.ownRWMutex (n.[internal.TaskNode, go!"status"]) (nodeP n R)

theorem TaskNode_setStatus (n : Loc) (R) (Q : IProp GF) (p' m' : GoString) :
    {{ isPkgInit (PROP := IProp GF) pkg_id.sync ∗ nodeLock n R ∗
       (∀ ph m c g, ▷ R 1 ph m c g ={⊤}=∗ ▷ R 1 p' m' c g ∗ Q) }}
      (App (App (Val (n @!! go.GoType.PointerType internal.TaskNode.ty @!! go!"setStatus")) (Val #p')) (Val #m'))
    {{ RET #(); nodeLock n R ∗ Q }} := by
  wp_start as ⟨Hl, Hvs⟩
  unfold nodeLock nodeP
  nsteps
  imod Hvs $$ HR with ⟨HR, HQ⟩
  relock
  all_goals (try wp_auto)
  all_goals wp_end

theorem TaskNode_setCancel (n : Loc) (R) (Q : IProp GF) (c' : GoFunc) :
    {{ isPkgInit (PROP := IProp GF) pkg_id.sync ∗ nodeLock n R ∗
       (∀ ph m c g, ▷ R 1 ph m c g ={⊤}=∗ ▷ R 1 ph m c' g ∗ Q) }}
      (App (Val (n @!! go.GoType.PointerType internal.TaskNode.ty @!! go!"setCancel")) (Val #c'))
    {{ RET #(); nodeLock n R ∗ Q }} := by
  wp_start as ⟨Hl, Hvs⟩
  unfold nodeLock nodeP
  nsteps
  imod Hvs $$ HR with ⟨HR, HQ⟩
  relock
  all_goals (try wp_auto)
  all_goals wp_end

theorem TaskNode_nextGen (n : Loc) (R) (Q : IProp GF) :
    {{ isPkgInit (PROP := IProp GF) pkg_id.sync ∗ nodeLock n R ∗
       (∀ ph m c g, ▷ R 1 ph m c g ={⊤}=∗ ▷ R 1 ph m c (g + W64 1) ∗ Q) }}
      (App (Val (n @!! go.GoType.PointerType internal.TaskNode.ty @!! go!"nextGen")) (Val #()))
    {{ RET #(); nodeLock n R ∗ Q }} := by
  wp_start as ⟨Hl, Hvs⟩
  unfold nodeLock nodeP
  nsteps
  imod Hvs $$ HR with ⟨HR, HQ⟩
  relock
  all_goals (try wp_auto)
  all_goals wp_end

theorem TaskNode_getPhase (n : Loc) (R) (Q : GoString → IProp GF) :
    {{ isPkgInit (PROP := IProp GF) pkg_id.sync ∗ nodeLock n R ∗
       (∀ ph m c g, ▷ R sync.rfrac ph m c g ={⊤}=∗ ▷ R sync.rfrac ph m c g ∗ Q ph) }}
      (App (Val (n @!! go.GoType.PointerType internal.TaskNode.ty @!! go!"getPhase")) (Val #()))
    {{ (r : GoString), RET #r; nodeLock n R ∗ Q r }} := by
  wp_start as ⟨Hl, Hvs⟩
  unfold nodeLock nodeP
  nsteps
  imod Hvs $$ HR with ⟨HR, HQ⟩
  relock
  all_goals (try wp_auto)
  all_goals wp_end

theorem TaskNode_getMessage (n : Loc) (R) (Q : GoString → IProp GF) :
    {{ isPkgInit (PROP := IProp GF) pkg_id.sync ∗ nodeLock n R ∗
       (∀ ph m c g, ▷ R sync.rfrac ph m c g ={⊤}=∗ ▷ R sync.rfrac ph m c g ∗ Q m) }}
      (App (Val (n @!! go.GoType.PointerType internal.TaskNode.ty @!! go!"getMessage")) (Val #()))
    {{ (r : GoString), RET #r; nodeLock n R ∗ Q r }} := by
  wp_start as ⟨Hl, Hvs⟩
  unfold nodeLock nodeP
  nsteps
  imod Hvs $$ HR with ⟨HR, HQ⟩
  relock
  all_goals (try wp_auto)
  all_goals wp_end

theorem TaskNode_getGen (n : Loc) (R) (Q : w64 → IProp GF) :
    {{ isPkgInit (PROP := IProp GF) pkg_id.sync ∗ nodeLock n R ∗
       (∀ ph m c g, ▷ R sync.rfrac ph m c g ={⊤}=∗ ▷ R sync.rfrac ph m c g ∗ Q g) }}
      (App (Val (n @!! go.GoType.PointerType internal.TaskNode.ty @!! go!"getGen")) (Val #()))
    {{ (r : w64), RET #r; nodeLock n R ∗ Q r }} := by
  wp_start as ⟨Hl, Hvs⟩
  unfold nodeLock nodeP
  nsteps
  imod Hvs $$ HR with ⟨HR, HQ⟩
  relock
  all_goals (try wp_auto)
  all_goals wp_end

/-- doCancel reads `cancel` under the lock and calls it with the lock released: the
callback may use the lock. -/
theorem TaskNode_doCancel (n : Loc) (R) (Q Q' : IProp GF) :
    {{ isPkgInit (PROP := IProp GF) pkg_id.sync ∗ nodeLock n R ∗
       (∀ ph m c g, ▷ R sync.rfrac ph m c g ={⊤}=∗ ▷ R sync.rfrac ph m c g ∗ Q ∗
          (Q -∗ nodeLock n R -∗ WP (App (Val #c) (Val #())) {{ v, ⌜v = #()⌝ ∗ Q' }})) }}
      (App (Val (n @!! go.GoType.PointerType internal.TaskNode.ty @!! go!"doCancel")) (Val #()))
    {{ RET #(); Q' }} := by
  wp_start as ⟨Hl, Hvs⟩
  unfold nodeLock nodeP
  nsteps
  imod Hvs $$ HR with ⟨HR, HQ, Hcall⟩
  relock
  (try wp_auto)
  ihave Hcall := Hcall $$ HQ Hl
  wp_apply wp_wand $$ Hcall
  iintro %v ⟨%hv, HQ⟩
  subst hv
  wp_auto
  wp_end

theorem suffix_len (a b l : GoString) (h1 : a <:+ l) (h2 : b <:+ l) (h : b.length ≤ a.length) : b <:+ a :=
  List.suffix_of_suffix_length_le h2 h1 h

/-- What a stalled message must tell unstall: it ends with "starting" exactly if the
phase was "starting". -/
def tells (m ph : GoString) : Prop := (go!"starting" <:+ m) ↔ ph = go!"starting"

theorem wp_Unspecified :
    {{ (True : IProp GF) }} (App (Val (@! stubs.fmt.Unspecified)) (Val #()))
    {{ (r : GoString), RET #r; True }} := by
  wp_start as _
  wp_auto
  wp_end

theorem TaskNode_markStalled (n : Loc) (R) (Q : GoString → Bool → IProp GF) (d : w64) :
    {{ isPkgInit (PROP := IProp GF) pkg_id.sync ∗ nodeLock n R ∗
       (∀ ph m c g, ▷ R 1 ph m c g ={⊤}=∗
         if ph = go!"starting" ∨ ph = go!"running" then
           ∀ m', ⌜tells m' ph⌝ ={⊤}=∗ ▷ R 1 go!"stalled" m' c g ∗ Q m' true
         else ▷ R 1 ph m c g ∗ Q go!"" false) }}
      (App (Val (n @!! go.GoType.PointerType internal.TaskNode.ty @!! go!"markStalled")) (Val #d))
    {{ (r : GoString) (b : Bool), RET (PairV #r #b); nodeLock n R ∗ Q r b }} := by
  wp_start as ⟨Hl, Hvs⟩
  unfold nodeLock nodeP
  nsteps
  by_cases h1 : ph = go!"starting"
  · subst h1
    msteps
    ihave Hvs := Hvs $$ HR
    imod Hvs with Hvs
    simp only [true_or, or_true, ↓reduceIte]
    imod Hvs $$ %_ [] with ⟨HR, HQ⟩
    rotate_left
    · relock
      all_goals (try wp_auto)
      all_goals wp_end
    · ipureintro; exact ⟨fun _ => rfl, fun _ => List.suffix_append _ _⟩
  · by_cases h2 : ph = go!"running"
    · subst h2
      msteps
      ihave Hvs := Hvs $$ HR
      imod Hvs with Hvs
      simp only [true_or, or_true, ↓reduceIte]
      imod Hvs $$ %_ [] with ⟨HR, HQ⟩
      rotate_left
      · relock
        all_goals (try wp_auto)
        all_goals wp_end
      · ipureintro
        refine ⟨fun h => ?_, fun h => absurd h h1⟩
        exact absurd (suffix_len _ _ _ h (List.suffix_append _ _) (by decide)) (by decide)
    · simp only [h1, h2, decide_false, Bool.not_false]
      msteps
      all_goals (try (exfalso; first | exact h1 rfl | exact h2 rfl | exact h1 (by assumption) | exact h2 (by assumption)))
      ihave Hvs := Hvs $$ HR
      imod Hvs with Hvs
      simp only [h1, h2, or_false, false_or, ↓reduceIte]
      icases Hvs with ⟨HR, HQ⟩
      relock
      all_goals (try wp_auto)
      all_goals wp_end

theorem wp_HasSuffix (s suf : GoString) :
    {{ (True : IProp GF) }} (App (App (Val (@! stubs.strings.HasSuffix)) (Val #s)) (Val #suf))
    {{ RET #(decide (suf <:+ s)); True }} := by
  wp_start as _
  wp_auto
  wp_apply github_com.mit_pdos.perennial.goose.model.strings.wp_string_len with %H1
  wp_apply github_com.mit_pdos.perennial.goose.model.strings.wp_string_len with %H2
  wp_if_destruct
  · wp_apply github_com.mit_pdos.perennial.goose.model.strings.wp_string_len with %H3
    wp_apply github_com.mit_pdos.perennial.goose.model.strings.wp_string_len with %H4
    wp_apply github_com.mit_pdos.perennial.goose.model.strings.wp_string_len with %H5
    have hle : suf.length ≤ s.length := by word
    have e1 : sint.nat (W64 (s.length : Int) - W64 (suf.length : Int)) = s.length - suf.length := by word
    have e2 : sint.nat (W64 (s.length : Int)) = s.length := by word
    rw [ite_eq_left (by refine ⟨?_, ?_, ?_⟩ <;> word), e1, e2]
    wp_auto
    rw [show (s.drop (s.length - suf.length)).take (s.length - (s.length - suf.length)) = s.drop (s.length - suf.length)
      from List.take_of_length_le (by simp)]
    rw [show decide (s.drop (s.length - suf.length) = suf) = decide (suf <:+ s) from
      decide_eq_decide.mpr ⟨fun h => h ▸ List.drop_suffix _ _, fun h => (List.suffix_iff_eq_drop.mp h).symm⟩]
    wp_end
  · rw [show false = decide (suf <:+ s) from (decide_eq_false (fun h => by have := h.length_le; word)).symm]
    wp_end

/-- The phase that unstall gives back. -/
def resumed (m : GoString) : GoString := if go!"starting" <:+ m then go!"starting" else go!"running"

theorem TaskNode_unstall (n : Loc) (R) (Q : GoString → Bool → IProp GF) :
    {{ isPkgInit (PROP := IProp GF) pkg_id.sync ∗ nodeLock n R ∗
       (∀ ph m c g, ▷ R 1 ph m c g ={⊤}=∗
         if ph = go!"stalled" then
           ∀ m', ⌜True⌝ ={⊤}=∗ ▷ R 1 (resumed m) m' c g ∗ Q (resumed m) true
         else ▷ R 1 ph m c g ∗ Q go!"" false) }}
      (App (Val (n @!! go.GoType.PointerType internal.TaskNode.ty @!! go!"unstall")) (Val #()))
    {{ (r : GoString) (b : Bool), RET (PairV #r #b); nodeLock n R ∗ Q r b }} := by
  wp_start as ⟨Hl, Hvs⟩
  unfold nodeLock nodeP
  nsteps
  by_cases h1 : ph = go!"stalled"
  · subst h1
    simp only [↓reduceIte]
    repeat' (first
      | wp_auto
      | wp_apply wp_HasSuffix
      | (rw [ite_eq_left (by assumption)])
      | wp_if_destruct)
    all_goals (
      ihave Hvs := Hvs $$ HR
      imod Hvs with Hvs
      simp only [↓reduceIte, resumed, Hif]
      imod Hvs $$ %_ [] with ⟨HR, HQ⟩
      rotate_left
      · relock
        all_goals (try wp_auto)
        all_goals wp_end
      · itrivial)
  · simp only [h1, decide_false, Bool.not_false]
    msteps
    all_goals (try (exfalso; first | exact h1 rfl | exact h1 (by assumption)))
    ihave Hvs := Hvs $$ HR
    imod Hvs with Hvs
    simp only [h1, ↓reduceIte]
    icases Hvs with ⟨HR, HQ⟩
    relock
    all_goals (try wp_auto)
    all_goals wp_end
def taskType (v : internal.types.Task) : GoString :=
  if v.Type' ≠ go!"" then v.Type'
  else if 0 < sint.Z v.Ports'.len ∨ v.LivenessProbe' ≠ null ∨ v.ReadinessProbe' ≠ null then go!"Service"
  else go!"Job"

theorem Task_GetType (t : Loc) (v : internal.types.Task) :
    {{ (t ↦□ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType internal.types.Task.ty @!! go!"GetType")) (Val #()))
    {{ (r : GoString), RET #r; ⌜r = taskType v⌝ }} := by
  wp_start as Ht
  iStructNamed Ht
  repeat' (first
    | wp_auto
    | wp_if_destruct
    | simp only [internal.types.TaskTypeJob, internal.types.TaskTypeService])
  all_goals (iapply HΦ; iframe; ipureintro; unfold taskType)
  all_goals (try (simp_all (config := { decide := true }); done))
  all_goals grind

/-- A node blocks its children unless it succeeded, was skipped, or is a service that runs. -/
def blocks (ph : GoString) (v : internal.types.Task) : Bool :=
  if ph = go!"running" ∨ ph = go!"stalled" then decide (taskType v = go!"Job")
  else !(decide (ph = go!"succeeded" ∨ ph = go!"skipped"))

theorem TaskNode_blocked (n : Loc) (R) (Q : GoString → IProp GF) (v : internal.types.Task) :
    {{ isPkgInit (PROP := IProp GF) pkg_id.sync ∗ nodeLock n R ∗ n.[internal.TaskNode, go!"Task"] ↦□ v ∗
       (∀ ph m c g, ▷ R sync.rfrac ph m c g ={⊤}=∗ ▷ R sync.rfrac ph m c g ∗ Q ph) }}
      (App (Val (n @!! go.GoType.PointerType internal.TaskNode.ty @!! go!"blocked")) (Val #()))
    {{ (r : Bool) (ph : GoString), RET #r; nodeLock n R ∗ Q ph ∗ ⌜r = blocks ph v⌝ }} := by
  wp_start as ⟨Hl, #Ht, Hvs⟩
  wp_auto
  wp_apply TaskNode_getPhase $$ [$Hl $Hvs] as %ph ⟨Hl, HQ⟩
  repeat' (first
    | wp_auto
    | wp_if_destruct
    | (wp_apply Task_GetType $$ Ht as %ty %Hty)
    | (wp_func_call; wp_call)
    | simp only [internal.types.TaskTypeJob, internal.types.TaskTypeService])
  all_goals (iapply HΦ; iframe; ipureintro; unfold blocks)
  all_goals (try (simp_all (config := { decide := true }); done))
  all_goals grind
end proof
end Perennial
