/-- One more byte that is not '=': the bytes before `i` are known, and byte `i` is new. -/
macro "one_more" : tactic => `(tactic| (
  intro j hj
  by_cases hji : j < Int64.toInt ‹Int64›
  · go_nodeep grind
  · have hje : j = Int64.toInt ‹Int64› := by omega
    subst hje
    intro h
    have h1 : (UInt8.toNat _ : Int) = 61 := h
    have h2 := UInt8.toNat_inj.1 (show UInt8.toNat _ = UInt8.toNat 61 from Int.ofNat.inj h1)
    first | go_nodeep exact absurd h2 (by assumption) | go_nodeep simp_all | go_nodeep grind))

theorem IndexEq.correct : IndexEq.spec := by
  intro s
  vcgen [IndexEq]
  all_goals go_auto
  all_goals first
    | done
    | (go_norm; refine ⟨by omega, by omega, ?_⟩; one_more)
    | (refine ⟨by omega, by omega, ?_⟩; one_more)
    | (refine ⟨by omega, by omega, ?_, by first | exact True.intro | go_nodeep assumption | go_nodeep simp_all | go_nodeep grind⟩; one_more)
    | (go_norm; refine ⟨by omega, by omega, ?_, by first | exact True.intro | go_nodeep assumption | go_nodeep simp_all | go_nodeep grind⟩; one_more)
    | (go_norm; go_nodeep grind)
    | (go_norm; go_nodeep simp_all)
go_spec IndexEq.correct
