/-
The proof tactic of the check suite. It does not name variables, cases or
branches of the Go code, so that a rewrite of a function with the same
behaviour usually keeps its proof.
-/
import Go2Lean
open Go2Lean Std.WP

namespace Suite

/-- What `strconv.ParseUint(s, 10, 16)` gives, in the words of the contracts. -/
@[spec high] theorem parseUint16 (s : GoString) :
    ⦃ True ⦄ Std.strconvParseUint s 10 16 ⦃ fun r =>
      (r.2 = none ↔ 0 ≤ Strconv.decimal s ∧ Strconv.decimal s < 65536) ∧
      (r.2 = none → (r.1.toNat : Int) = Strconv.decimal s) ∧ r.1.toNat < 65536 ∧
      (Strconv.decimal s < 0 → r.1.toNat = 0 ∨ r.1.toNat = 65535) ⦄ := by
  have h := Strconv.parseUint_decimal s 16 (by decide)
  have e := Strconv.parseUint_decimal_err s 16 (by decide)
  have e16 : (16 : Int64).toInt.toNat = 16 := by decide
  rw [e16] at h e
  vcgen
  all_goals (simp at h e; grind)

theorem toNat_add (a b : Int) (ha : 0 ≤ a) (hb : 0 ≤ b) : (a + b).toNat = a.toNat + b.toNat := by
  omega

end Suite

/-- Finish a goal about the elements up to `i + 1`: the last one, or one before. -/
macro "suite_last" : tactic => `(tactic| (
  go_norm
  repeat' apply And.intro
  all_goals first
    | omega
    | (intro j hj
       first
         | grind
         | (rename_i i _ _ _ _ _ _ _
            grind))
    | grind))

/-- Finish goals about the bytes of a part of a string. -/
macro "suite_index" : tactic => `(tactic| (
  go_norm
  simp only [Int.toNat_zero, Nat.zero_add, Int.sub_zero] at *
  repeat' apply And.intro
  all_goals (try intro j hj)
  all_goals (try apply And.intro)
  all_goals (try (first | omega | grind))
  all_goals (try simp (disch := omega) only [Suite.toNat_add, Int.toNat_natCast, Int.toNat_one] at *)
  all_goals grind))

macro "suite_finish" : tactic => `(tactic| first
  | (go_auto; done)
  | go_nodeep (rfl)
  | go_nodeep (simp_all [Slice.ofList]; done)
  | go_nodeep (suite_last <;> done)
  | go_nodeep (suite_index <;> done)
  | go_nodeep (simp_all <;> grind)
  | go_nodeep (split <;> simp_all <;> done)
  | ((first | go_nodeep go_norm | skip) <;> fail "suite: this condition of the contract is not proved"))

macro "suite" "[" defs:Lean.Parser.Tactic.simpLemma,* "]" : tactic => `(tactic| (
  vcgen [$defs,*]
  all_goals (try go_nodeep go_fn_inst)
  all_goals suite_finish))
