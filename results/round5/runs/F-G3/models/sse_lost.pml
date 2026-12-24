/* server.go:81-90 against the broadcast goroutine 27-44 */
bool phaseDone, stored, bcast; chan stream=[4] of {bool}; bool shown;
active proctype Handler() { stream!phaseDone; stored=1; end: do :: stream?shown od }
active proctype Task() { phaseDone=1; if :: stored -> stream!phaseDone :: else fi; bcast=1 }
active proctype Check() { timeout -> assert(shown==phaseDone) }
