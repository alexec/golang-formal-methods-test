/* proc/container.go:46-96,163: hash covers only the Task JSON; the container is never removed after it exits */
byte ctx=1 /* version of the build context */, ctr=0 /* version in the container, 0=none */;
inline run_() { if :: ctr!=0 -> skip /* same hash: "already exists, skipping build/pull" */ :: else -> ctr=ctx fi; assert(ctr==ctx) }
active proctype P() { run_(); ctx=2; /* a watched source file changes */ run_() }
