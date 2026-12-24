/-- The spec of `strconv.ParseUint` in the form of the contract. -/
theorem parsePort.correct : parsePort.spec := by
  intro s
  vcgen [parsePort]
  all_goals rename_i r e h hs
  all_goals
    have ⟨d1, d2, d3⟩ := Strconv.parseUint_decimal s 16 (by decide)
    have h16 : (16 : Int64).toInt.toNat = 16 := by decide
    rw [← h] at d1 d2 d3
    simp only [h16, Nat.reducePow, Nat.reduceSub] at d1 d2 d3
    simp only [conv_uint64_uint16, Nat.mod_eq_of_lt d3]
  · exact d2 (d1.2 ⟨hs.1, by omega⟩)
go_spec parsePort.correct

