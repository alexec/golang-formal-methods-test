/-
Bounded checks: run the model of the current source on each input of a finite
list, and report the first input that breaks the property.
-/
import Go2Lean
import Lean
open Go2Lean

namespace Check

def str (s : GoString) : String := (String.fromUTF8? ⟨s.data⟩).getD "?"
def gs (s : String) : GoString := GoString.ofBytes s.toUTF8.data.toList
def strs (l : Slice GoString) : List String := l.data.toList.map str
def sl {α} (l : List α) : Slice α := if h : l.length < 2 ^ 63 then Slice.ofList l h else Slice.ofList []

/-- A map with these entries. -/
def mp {K V} [BEq K] [LawfulBEq K] [DecidableEq K] (l : List (K × V)) : GoMap K V :=
  l.foldl (fun m (k, v) => (m.insert k v).toOption.getD m) GoMap.make

/-- The value of a call, or none for a panic. -/
def val {α} (x : GoM α) : Option α := x.toOption

def all {α} [Repr α] (name : String) (inputs : List α) (p : α → Bool) : Lean.Elab.Command.CommandElabM Unit := do
  match inputs.find? (fun i => !p i) with
  | some i => Lean.logError m!"VIOLATION {name}: false for {repr i}"
  | none => Lean.logInfo m!"HOLDS {name}: {inputs.length} inputs"

def one (name : String) (p : Bool) := all name [()] (fun _ => p)

/-- `a` comes before `b`, and both are in the list one time. -/
def before (l : List String) (a b : String) : Bool :=
  l.count a == 1 && l.count b == 1 && l.idxOf a < l.idxOf b

def after (l : List String) (a : String) : List String := l.drop (l.idxOf a + 1)
def upto (l : List String) (a : String) : List String := l.take (l.idxOf a)
def statuses (l : List String) : List String :=
  l.filterMap fun s => if s.startsWith "status:" then some (s.drop 7).toString else none

end Check
