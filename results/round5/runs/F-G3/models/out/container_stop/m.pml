/* proc/container.go: stop goroutine of run 1 (190-195, 256-283) against run 2 (62, 163-187).
 * Same container name and hash, so the same container is started again. Run 1 already exited by itself. */
bool exists=1, up=0, cancelled1; byte owner; 
active proctype Stop1() { bool f; cancelled1; f=exists; /* getContainer by name */
  if :: f -> atomic { if :: up -> up=0; assert(owner!=2) /* stopped the container of run 2 */ :: else fi } :: else fi }
active proctype Main() { cancelled1=1; /* restart(): cancel(), then event; or defer cancel() */
  /* run 2 */ exists; /* ContainerCreate: conflict, ignored */ atomic { up=1; owner=2 } }
