/* proc/kubernetes.go:301-333 and 344-385: Load then Store, two processPod calls (Add, Update). */
bool mark; byte tails;
active [2] proctype Tail() { if :: mark -> goto e :: else fi; mark=1; tails++; assert(tails<=1); tails--; mark=0; e: skip }
