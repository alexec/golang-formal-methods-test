/* server.go:73-111: the handler fills its own stream before it reads it. CAP scaled 100 -> 3 */
#define CAP 3
#ifndef NODES
#define NODES 4
#endif
chan stream=[CAP] of {byte};
active proctype Handler() { byte i; do :: i<NODES -> stream!i; i++ :: else -> break od; end: do :: stream?_ od }
