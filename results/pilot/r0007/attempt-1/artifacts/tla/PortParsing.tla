---- MODULE PortParsing ----
EXTENDS Naturals, Integers, TLC

CONSTANT Inputs

(***************************************************************************)
(* Model the numeric branch of Ports.UnmarshalJSON: json.Unmarshal accepts  *)
(* an int, then Go's uint16 conversion wraps modulo 65536.                  *)
(* Valid ports are represented as 1..65535.                                *)
(***************************************************************************)
Wrapped(i) == i % 65536
Accepted(i) == TRUE
Valid(i) == i \in 1..65535

Init == \E i \in Inputs : Accepted(i) /\ ~Valid(i)
Next == FALSE

NoOutOfRangeAccepted == \A i \in Inputs : Accepted(i) => Valid(i)

THEOREM Init => ~NoOutOfRangeAccepted
    BY DEF Init, NoOutOfRangeAccepted

====
