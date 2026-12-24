package host

// internal/proc/host.go. Signals that the group leader gets when ctx is done.
type Cmd struct {
	first   string // first signal that the leader gets
	started bool
}

// proc/proc.go:25 guards host with len(GetCommand()) > 0
// host.go:33-35: command[0] and command[1:] are in bounds.
// @ requires len(command) > 0 && acc(command)
// @ ensures  acc(command)
func args(command []string) (path string, n int) {
	path = command[0]
	n = len(command[1:])
	return
}

// os/exec CommandContext: "cmd.Cancel = func() error { return cmd.Process.Kill() }".
// exec's watcher calls Cancel at once when ctx is done.
// @ requires acc(c) && c.started && c.first == ""
// @ ensures  acc(c) && c.started && c.first == "KILL"
func (c *Cmd) execOnDone() { c.first = "KILL" }

// host.go:57-62,72: this goroutine is not ordered with exec's watcher
// @ requires acc(c) && c.started
// @ ensures  acc(c) && c.started && c.first == (old(c.first) == "" ? "TERM" : old(c.first))
func (c *Cmd) stop() {
	if c.first == "" {
		c.first = "TERM"
	}
}

// The process must get SIGTERM first and then the grace period.
// @ requires acc(c) && c.started && c.first == ""
// @ ensures  acc(c)
// @ ensures  c.first == "TERM"
func onCtxDone(c *Cmd, execFirst bool) {
	if execFirst {
		c.execOnDone()
		c.stop()
	} else {
		c.stop()
	}
}

// Positive control: with cmd.Cancel set to send SIGTERM both orders are correct.
// @ requires acc(c) && c.started && c.first == ""
// @ ensures  acc(c)
// @ ensures  c.first == "TERM"
func onCtxDoneFixed(c *Cmd, execFirst bool) {
	if execFirst {
		c.stop() // cmd.Cancel = SIGTERM
		c.stop()
	} else {
		c.stop()
	}
}
