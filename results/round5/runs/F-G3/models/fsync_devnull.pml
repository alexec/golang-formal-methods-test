/* run.go:529-546 with log: /dev/null. The verifier makes the real system calls. */
c_code { \#include <fcntl.h>
\#include <unistd.h>
\#include <errno.h>
\#include <stdio.h>
};
int w; int s;
active proctype P() { c_code { int fd=open("/dev/null",O_RDWR|O_CREAT|O_TRUNC,0666); now.w=write(fd,"x\n",2); now.s=fsync(fd); printf("write=%d fsync=%d errno=%d\n",now.w,now.s,errno); close(fd); };
  assert(w==2); assert(s==0) }
