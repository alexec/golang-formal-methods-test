package conc

import "sync"

func zzSender(ch chan int, wg *sync.WaitGroup) {
	for i := 0; i < 3; i++ {
		ch <- 1
	}
	wg.Done()
}

func zzSet(n *TaskNode, wg *sync.WaitGroup) {
	n.setStatus("succeeded", "m")
	wg.Done()
}

func zzStall(n *TaskNode, wg *sync.WaitGroup) {
	n.markStalled(1)
	wg.Done()
}

func zzUnstall(n *TaskNode, wg *sync.WaitGroup) {
	n.unstall()
	wg.Done()
}

// S_Stall: the stall timer never overwrites the phase that the task sets.
//
//lean:system
func S_Stall() {
	n := &TaskNode{Phase: "running", Message: "x"}
	var wg sync.WaitGroup
	wg.Add(2)
	go zzSet(n, &wg)
	go zzStall(n, &wg)
	wg.Wait()
	p := n.getPhase()
	if p != "succeeded" {
		panic("the phase is lost")
	}
}

// S_Unstall: the output of the process never overwrites the phase that the task sets.
//
//lean:system
func S_Unstall() {
	n := &TaskNode{Phase: "stalled", Message: "running"}
	var wg sync.WaitGroup
	wg.Add(2)
	go zzSet(n, &wg)
	go zzUnstall(n, &wg)
	wg.Wait()
	p := n.getPhase()
	if p != "succeeded" {
		panic("the phase is lost")
	}
}

func zzGen(n *TaskNode, wg *sync.WaitGroup) {
	n.nextGen()
	n.setCancel(1)
	wg.Done()
}

// S_Gen: no run of a node is lost, and the main loop reads it with no data race.
//
//lean:system
func S_Gen() {
	n := &TaskNode{}
	var wg sync.WaitGroup
	wg.Add(1)
	go zzGen(n, &wg)
	n.nextGen()
	n.doCancel()
	wg.Wait()
	g := n.getGen()
	if g != 2 {
		panic("a run is lost")
	}
}

// S_Read: the main loop and the server read the phase and the message.
//
//lean:system
func S_Read() {
	n := &TaskNode{Phase: "running"}
	var wg sync.WaitGroup
	wg.Add(1)
	go zzSet(n, &wg)
	n.getPhase()
	n.getMessage()
	n.getPhase()
	wg.Wait()
}

func zzWrite(lw *logWriter, wg *sync.WaitGroup) {
	lw.Write([]int{1, 10})
	wg.Done()
}

// S_LogWriter: stdout and stderr use one logWriter.
//
//lean:system
func S_LogWriter() {
	lw := &logWriter{}
	var wg sync.WaitGroup
	wg.Add(2)
	go zzWrite(lw, &wg)
	go zzWrite(lw, &wg)
	wg.Wait()
}
