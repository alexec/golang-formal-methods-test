import Perennial.Proof.ProofPrelude
import Perennial.Golang.Theory
import Kit.GeneratedProof.github_com.kitproj.kit.internal.verified.phase
import Kit.GeneratedProof.github_com.kitproj.kit.internal.verified.hook
import Kit.GeneratedProof.github_com.kitproj.kit.internal.types

set_option maxRecDepth 100000
noncomputable section
namespace Perennial
open Iris Iris.BI Iris.ProgramLogic Iris.Std OFE

/-- Steps through loop-free code: straight-line steps, calls of functions of
the slice (stepped into), and a case split at each branch. -/
macro "steps" : tactic => `(tactic|
  repeat' (first
    | wp_auto
    | wp_if_destruct
    | (wp_func_call; wp_call)
    | (wp_method_call; wp_call)
    | wp_alloc_auto
    | simp only [github_com.kitproj.kit.internal.types.TaskTypeJob, github_com.kitproj.kit.internal.types.TaskTypeService]))

/-- Ends a path: gives the postcondition and proves its pure part. -/
macro "fin" : tactic => `(tactic|
  (all_goals (try wp_end)
   all_goals (try (iframe))
   all_goals (try ipureintro)
   all_goals (try (simp_all (config := { decide := true }); done))
   all_goals (try grind)))

section proof
variable [GooseExts] [GooseSemantics] [GooseInterp]
variable [go_gctx : GoGlobalContext]
variable {hlc : HasLC} {GF : BundledGFunctors} [hG : HeapGS hlc GF]
variable [sem : go.Semantics]

open github_com.kitproj.kit.internal.verified in
theorem hook_ForTask [hook.Assumptions] (f : Bool) (s e : GoString) :
    {{ (True : IProp GF) }}
      (App (App (App (Val (@! hook.ForTask)) (Val #f)) (Val #s)) (Val #e))
    {{ (r : GoString), RET #r; ⌜r = if f then e else s⌝ }} := by
  wp_start as _
  steps
  fin

open github_com.kitproj.kit.internal.verified in
theorem hook_ForGraph [hook.Assumptions] (f c : Bool) (s e : GoString) :
    {{ (True : IProp GF) }}
      (App (App (App (App (Val (@! hook.ForGraph)) (Val #f)) (Val #c)) (Val #s)) (Val #e))
    {{ (r : GoString), RET #r; ⌜r = if f then e else if c then s else go!""⌝ }} := by
  wp_start as _
  steps
  fin

open github_com.kitproj.kit.internal.verified in
theorem phase_Blocked [phase.Assumptions] (p : GoString) (j : Bool) :
    {{ (True : IProp GF) }}
      (App (App (Val (@! phase.Blocked)) (Val #p)) (Val #j))
    {{ (r : Bool), RET #r; ⌜r = if p = go!"running" ∨ p = go!"stalled" then j
             else !(decide (p = go!"succeeded" ∨ p = go!"skipped"))⌝ }} := by
  wp_start as _
  steps
  fin

open github_com.kitproj.kit.internal
variable [package_sem : types.Assumptions]

/-- "Service" or "Job": the type field, else a service if there are ports or probes. -/
def taskType (v : types.Task) : GoString :=
  if v.Type' ≠ go!"" then v.Type'
  else if 0 < sint.Z v.Ports'.len ∨ v.LivenessProbe' ≠ null ∨ v.ReadinessProbe' ≠ null then go!"Service"
  else go!"Job"

def restartPolicy (v : types.Task) : GoString :=
  if v.RestartPolicy' ≠ go!"" then v.RestartPolicy'
  else if taskType v = go!"Service" then go!"Always" else go!"Never"

local notation "sec" => W64 1000000000

def period (v : types.Probe) : w64 :=
  if v.PeriodSeconds' = W32 0 then W64 5000000000 else W64 (sint.Z v.PeriodSeconds') * sec

theorem Port_GetHostPort (v : types.Port) :
    {{ (True : IProp GF) }}
      (App (Val (v @!! types.Port.ty @!! go!"GetHostPort")) (Val #()))
    {{ (r : w16), RET #r; ⌜r = if v.HostPort' = W16 0 then v.ContainerPort' else v.HostPort'⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

theorem Task_GetType (t : Loc) (v : types.Task) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetType")) (Val #()))
    {{ (r : GoString), RET #r; t ↦ v ∗ ⌜r = taskType v⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  all_goals (unfold taskType)
  fin

theorem Task_GetRestartPolicy (t : Loc) (v : types.Task) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetRestartPolicy")) (Val #()))
    {{ (r : GoString), RET #r; t ↦ v ∗ ⌜r = restartPolicy v⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  all_goals (unfold restartPolicy taskType)
  fin

theorem Task_HasMutex (t : Loc) (v : types.Task) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"HasMutex")) (Val #()))
    {{ (r : Bool), RET #r; t ↦ v ∗ ⌜r = decide (v.Mutex' ≠ go!"")⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

theorem Task_GetLivenessProbe (t : Loc) (v : types.Task) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetLivenessProbe")) (Val #()))
    {{ (r : Loc), RET #r; t ↦ v ∗ ⌜r = v.LivenessProbe'⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

theorem Probe_GetPeriod (v : types.Probe) :
    {{ (True : IProp GF) }}
      (App (Val (v @!! types.Probe.ty @!! go!"GetPeriod")) (Val #()))
    {{ (r : w64), RET #r; ⌜r = period v⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  all_goals (unfold period)
  fin

theorem Probe_GetInitialDelay (v : types.Probe) :
    {{ (True : IProp GF) }}
      (App (Val (v @!! types.Probe.ty @!! go!"GetInitialDelay")) (Val #()))
    {{ (r : w64), RET #r; ⌜r = if v.InitialDelaySeconds' = W32 0 then period v else W64 (sint.Z v.InitialDelaySeconds') * sec⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  all_goals (unfold period)
  fin

theorem Probe_GetFailureThreshold (v : types.Probe) :
    {{ (True : IProp GF) }}
      (App (Val (v @!! types.Probe.ty @!! go!"GetFailureThreshold")) (Val #()))
    {{ (r : w64), RET #r; ⌜r = if v.FailureThreshold' = W32 0 then W64 20 else W64 (sint.Z v.FailureThreshold')⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

theorem Probe_GetSuccessThreshold (v : types.Probe) :
    {{ (True : IProp GF) }}
      (App (Val (v @!! types.Probe.ty @!! go!"GetSuccessThreshold")) (Val #()))
    {{ (r : w64), RET #r; ⌜r = if v.SuccessThreshold' = W32 0 then W64 1 else W64 (sint.Z v.SuccessThreshold')⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

theorem Task_GetOnSuccess (t l : Loc) (v : types.Task) (lc : types.Lifecycle) (hl : v.Lifecycle' = l) :
    {{ (t ↦ v ∗ l ↦ lc : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetOnSuccess")) (Val #()))
    {{ (r : GoString), RET #r; ⌜r = lc.OnSuccess'⌝ }} := by
  subst hl
  wp_start as ⟨Ht, Hl⟩
  ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht
  ihave %Hnn := typedPointsto_not_null _ _ _ $$ Hl
  steps
  fin

theorem Task_GetOnSuccess_nil (t : Loc) (v : types.Task) (hl : v.Lifecycle' = null) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetOnSuccess")) (Val #()))
    {{ (r : GoString), RET #r; ⌜r = go!""⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

theorem Task_GetOnFailure (t l : Loc) (v : types.Task) (lc : types.Lifecycle) (hl : v.Lifecycle' = l) :
    {{ (t ↦ v ∗ l ↦ lc : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetOnFailure")) (Val #()))
    {{ (r : GoString), RET #r; ⌜r = lc.OnFailure'⌝ }} := by
  subst hl
  wp_start as ⟨Ht, Hl⟩
  ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht
  ihave %Hnn := typedPointsto_not_null _ _ _ $$ Hl
  steps
  fin

theorem Task_GetOnFailure_nil (t : Loc) (v : types.Task) (hl : v.Lifecycle' = null) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetOnFailure")) (Val #()))
    {{ (r : GoString), RET #r; ⌜r = go!""⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

theorem Task_Validate (t : Loc) (v : types.Task) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"Validate")) (Val #()))
    {{ (r : GoInterface), RET #r; t ↦ v ∗ ⌜r = interface.nil ↔
        ¬ (0 < sint.Z v.Command'.len ∧ v.Sh' ≠ go!"") ∧
        ¬ (0 < sint.Z v.Manifests'.len ∧ (0 < sint.Z v.Command'.len ∨ v.Sh' ≠ go!"" ∨ v.Image' ≠ go!""))⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

theorem Task_GetReadinessProbe_set (t : Loc) (v : types.Task) (h : v.ReadinessProbe' ≠ null) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetReadinessProbe")) (Val #()))
    {{ (r : Loc), RET #r; ⌜r = v.ReadinessProbe'⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

theorem Task_GetReadinessProbe_none (t : Loc) (v : types.Task) (h : v.ReadinessProbe' = null) (h2 : v.Ports'.len = W64 0) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetReadinessProbe")) (Val #()))
    {{ (r : Loc), RET #r; ⌜r = null⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

theorem Task_GetReadinessProbe_port (t : Loc) (v : types.Task) (ps : List types.Port) (p : types.Port)
    (h : v.ReadinessProbe' = null) (hp : ps[0]? = some p) :
    {{ (t ↦ v ∗ v.Ports' ↦* ps : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetReadinessProbe")) (Val #()))
    {{ (r : Loc), RET #r; ∃ pr : types.Probe, r ↦ pr ∗ pr.TCPSocket' ↦ (types.TCPSocketAction.mk (if p.HostPort' = W16 0 then p.ContainerPort' else p.HostPort')) }} := by
  wp_start as ⟨Ht, Hs⟩
  ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht
  ihave %Hlen := ownSlice_len _ _ _ $$ Hs
  have H0 : 0 < sint.Z v.Ports'.len := by
    rcases ps with _ | _
    · simp at hp
    · simp only [List.length_cons] at Hlen; word
  have HX : 0 ≤ sint.Z (W64 0) ∧ sint.Z (W64 0) < sint.Z v.Ports'.len := by constructor <;> word
  repeat' (first
    | wp_auto
    | (simp only [HX, and_self, ↓reduceIte]
       wp_apply (wp_load_slice_index v.Ports' (sint.Z (W64 0)) ps _ p (by word)) $$ [Hs] with Hs
       · iframe; ipureintro; exact hp)
    | wp_if_destruct
    | (wp_method_call; wp_call)
    | wp_alloc_auto)
  all_goals (try (exfalso; first | exact Hif H0 | exact Hif h | simp_all; done))
  all_goals (iapply HΦ; iexists _; iframe)
  all_goals (simp only [Hif, ↓reduceIte])
  all_goals (iframe)

theorem Spec_GetTerminationGracePeriod_nil (t : Loc) (v : types.Spec)
    (h : v.TerminationGracePeriodSeconds' = null) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Spec.ty @!! go!"GetTerminationGracePeriod")) (Val #()))
    {{ (r : w64), RET #r; ⌜r = W64 3000000000⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

theorem Spec_GetTerminationGracePeriod (t l : Loc) (v : types.Spec) (n : w32)
    (h : v.TerminationGracePeriodSeconds' = l) :
    {{ (t ↦ v ∗ l ↦ n : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Spec.ty @!! go!"GetTerminationGracePeriod")) (Val #()))
    {{ (r : w64), RET #r; ⌜r = W64 (sint.Z n) * sec⌝ }} := by
  subst h
  wp_start as ⟨Ht, Hl⟩
  ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht
  ihave %Hnn := typedPointsto_not_null _ _ _ $$ Hl
  steps
  all_goals (try contradiction)
  all_goals (iapply HΦ; ipureintro; first | with_reducible rfl | (rw [BitVec.mul_comm]; with_reducible rfl))

theorem Task_GetStalledTimeout_nil (t : Loc) (v : types.Task) (h : v.StalledTimeout' = null) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetStalledTimeout")) (Val #()))
    {{ (r : w64), RET #r; ⌜r = W64 30000000000⌝ }} := by
  wp_start as Ht
  try (ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht)
  steps
  fin

open github_com.kitproj.kit.stubs.k8s_io.apimachinery.pkg.apis in
theorem Task_GetStalledTimeout (t l : Loc) (v : types.Task) (d : «meta».v1.Duration) (h : v.StalledTimeout' = l) :
    {{ (t ↦ v ∗ l ↦ d : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetStalledTimeout")) (Val #()))
    {{ (r : w64), RET #r; ⌜r = d.Duration'⌝ }} := by
  subst h
  wp_start as ⟨Ht, Hl⟩
  ihave %Htnn := typedPointsto_not_null _ _ _ $$ Ht
  ihave %Hnn := typedPointsto_not_null _ _ _ $$ Hl
  steps
  fin

theorem Ports_Len (v : types.Ports) :
    {{ (True : IProp GF) }}
      (App (Val (v @!! types.Ports.ty @!! go!"Len")) (Val #()))
    {{ RET #v.len; True }} := by
  wp_start as _
  steps
  fin

/-- GetCommand is the command if there is one. -/
theorem Task_GetCommand_command (t : Loc) (v : types.Task) (h : 0 < sint.Z v.Command'.len) :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetCommand")) (Val #()))
    {{ (r : GoSlice), RET #r; ⌜r = v.Command'⌝ }} := by
  wp_start as Ht
  steps
  fin

/-- ... nothing if there is no shell script either ... -/
theorem Task_GetCommand_none (t : Loc) (v : types.Task) (h : v.Command'.len = W64 0) (h2 : v.Sh' = go!"") :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetCommand")) (Val #()))
    {{ (r : GoSlice), RET #r; ⌜r.len = W64 0⌝ }} := by
  wp_start as Ht
  steps
  fin

/-- ... and otherwise `sh -c <script>`. -/
theorem Task_GetCommand_sh (t : Loc) (v : types.Task) (h : v.Command'.len = W64 0) (h2 : v.Sh' ≠ go!"") :
    {{ (t ↦ v : IProp GF) }}
      (App (Val (t @!! go.GoType.PointerType types.Task.ty @!! go!"GetCommand")) (Val #()))
    {{ (r : GoSlice), RET #r; r ↦* [go!"sh", go!"-c", v.Sh'] }} := by
  wp_start as Ht
  repeat' (first
    | wp_auto
    | wp_if_destruct
    | (wp_apply wp_slice_literal [go!"sh", go!"-c", v.Sh']
       isplitr
       · ipureintro; rfl
       iintro %sl ⟨Hsl, -⟩))
  all_goals (try (exfalso; first | exact h2 Hif | (rw [h] at Hif; exact absurd Hif (by decide))))
  all_goals (iapply HΦ; iexact Hsl)

theorem EnvVar_String (v : types.EnvVar) :
    {{ (True : IProp GF) }}
      (App (Val (v @!! types.EnvVar.ty @!! go!"String")) (Val #()))
    {{ (r : GoString), RET (PairV #r #interface.nil); ⌜r = v.Name' ++ go!"=" ++ v.Value'⌝ }} := by
  wp_start as Ht
  steps
  fin

/-- GetReadinessProbe accepts a nil task. -/
theorem Task_GetReadinessProbe_nilTask :
    {{ (True : IProp GF) }}
      (App (Val ((null : Loc) @!! go.GoType.PointerType types.Task.ty @!! go!"GetReadinessProbe")) (Val #()))
    {{ (r : Loc), RET #r; ⌜r = null⌝ }} := by
  wp_start as _
  steps
  fin

/-- GetLivenessProbe accepts a nil task. -/
theorem Task_GetLivenessProbe_nilTask :
    {{ (True : IProp GF) }}
      (App (Val ((null : Loc) @!! go.GoType.PointerType types.Task.ty @!! go!"GetLivenessProbe")) (Val #()))
    {{ (r : Loc), RET #r; ⌜r = null⌝ }} := by
  wp_start as _
  steps
  fin

/-- HasMutex accepts a nil task. -/
theorem Task_HasMutex_nilTask :
    {{ (True : IProp GF) }}
      (App (Val ((null : Loc) @!! go.GoType.PointerType types.Task.ty @!! go!"HasMutex")) (Val #()))
    {{ (r : Bool), RET #r; ⌜r = false⌝ }} := by
  wp_start as _
  steps
  fin

/-- Less compares the host ports. -/
theorem Ports_Less (s : GoSlice) (ps : List types.Port) (i j : w64) (a b : types.Port)
    (hi : 0 ≤ sint.Z i) (hj : 0 ≤ sint.Z j) (ha : ps[sint.nat i]? = some a) (hb : ps[sint.nat j]? = some b) :
    {{ (s ↦*□ ps : IProp GF) }}
      (App (App (Val ((s : types.Ports) @!! types.Ports.ty @!! go!"Less")) (Val #i)) (Val #j))
    {{ RET #(decide (uint.Z a.HostPort' < uint.Z b.HostPort')); True }} := by
  wp_start as #Hs
  ihave %Hlen := ownSlice_len _ _ _ $$ Hs
  have h1 := (List.getElem?_eq_some_iff.1 ha).1
  have h2 := (List.getElem?_eq_some_iff.1 hb).1
  have h3 : sint.Z i < sint.Z s.len := by word
  have h4 : sint.Z j < sint.Z s.len := by word
  have ci : (0 ≤ sint.Z i ∧ sint.Z i < sint.Z s.len) = True := eq_true ⟨hi, h3⟩
  have cj : (0 ≤ sint.Z j ∧ sint.Z j < sint.Z s.len) = True := eq_true ⟨hj, h4⟩
  icases ownSlice_elem_acc (sint.Z i) a s _ ps hi ha $$ Hs with ⟨#Hv, -⟩
  icases ownSlice_elem_acc (sint.Z j) b s _ ps hj hb $$ Hs with ⟨#Hw, -⟩
  iStructNamedSuffix Hv "1"
  iStructNamedSuffix Hw "2"
  repeat (first | wp_auto | simp only [ci, cj, ↓reduceIte])
  wp_end

/-- Swap exchanges two elements. -/
theorem Ports_Swap (s : GoSlice) (ps : List types.Port) (i j : w64) (a b : types.Port)
    (hi : 0 ≤ sint.Z i) (hj : 0 ≤ sint.Z j) (ha : ps[sint.nat i]? = some a) (hb : ps[sint.nat j]? = some b) :
    {{ (s ↦* ps : IProp GF) }}
      (App (App (Val ((s : types.Ports) @!! types.Ports.ty @!! go!"Swap")) (Val #i)) (Val #j))
    {{ RET #(); s ↦* (ps.set (sint.nat i) b).set (sint.nat j) a }} := by
  wp_start as Hs
  ihave %Hlen := ownSlice_len _ _ _ $$ Hs
  have h1 := (List.getElem?_eq_some_iff.1 ha).1
  have h2 := (List.getElem?_eq_some_iff.1 hb).1
  have h3 : sint.Z i < sint.Z s.len := by word
  have h4 : sint.Z j < sint.Z s.len := by word
  have ci : (0 ≤ sint.Z i ∧ sint.Z i < sint.Z s.len) = True := eq_true ⟨hi, h3⟩
  have cj : (0 ≤ sint.Z j ∧ sint.Z j < sint.Z s.len) = True := eq_true ⟨hj, h4⟩
  repeat (first | wp_auto | simp only [ci, cj, ↓reduceIte])
  wp_apply wp_load_slice_index s (sint.Z j) ps _ b hj $$ [Hs] with Hs
  · iframe Hs; ipureintro; exact hb
  repeat (first | wp_auto | simp only [ci, cj, ↓reduceIte])
  wp_apply wp_load_slice_index s (sint.Z i) ps _ a hi $$ [Hs] with Hs
  · iframe Hs; ipureintro; exact ha
  repeat (first | wp_auto | simp only [ci, cj, ↓reduceIte])
  wp_apply wp_store_slice_index s (sint.Z i) ps b $$ [Hs] with Hs
  · iframe Hs; ipureintro; exact ⟨hi, by word⟩
  repeat (first | wp_auto | simp only [ci, cj, ↓reduceIte])
  wp_apply wp_store_slice_index s (sint.Z j) _ a $$ [Hs] with Hs
  · iframe Hs; ipureintro; exact ⟨hj, by simp only [List.length_set]; word⟩
  repeat (first | wp_auto | simp only [ci, cj, ↓reduceIte])
  wp_end
end proof
end Perennial
