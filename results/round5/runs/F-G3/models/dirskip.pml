/* types/task.go:172-202. watch=[src] is a directory. Writing src/a.go in place changes a.go's mtime, not src's. */
byte now=1, mdir=1, mfile=1, mtarget; bool skipped;
active proctype P() { now++; mtarget=now;      /* first build */
  now++; if :: mfile=now /* edit in place */ :: mfile=now; mdir=now /* save by rename or new file */ fi;
  skipped = (mtarget > mdir);                   /* Skip() stats only the watch entry */
  assert(!(skipped && mfile>mtarget)) }
