---- MODULE PortBounds ----
EXTENDS Integers

CONSTANT Inputs
VARIABLE x

Expected(v) == 1 <= v /\ v <= 65535
\* This is the conversion performed after json.Unmarshal into Go's int:
\* uint16(x), represented as modulo 65536 for the bounded model.
Observed(v) == v % 65536

Init == x \in Inputs
Next == x' = x
TypeOK == x \in Inputs
ParserAgreement == (Observed(x) = x) <=> Expected(x)

=============================================================================
