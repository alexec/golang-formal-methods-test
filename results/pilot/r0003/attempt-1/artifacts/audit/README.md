# Audit artifacts

`PortBounds.tla` models the uint16 narrowing performed by JSON numeric port
decoding and asks TLC to check that invalid values are not accepted.
`SchedulerDispatch.tla` models the generation-based child dispatch filter for
two parents. These are audit-only artifacts; production files are unchanged.
