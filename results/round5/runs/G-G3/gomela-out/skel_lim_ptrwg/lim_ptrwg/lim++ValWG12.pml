// num_comm_params=0
// num_mand_comm_params=0
// num_opt_comm_params=0

// git_link=https://github.com//blob///home/user/w-68e7afad/skel/lim_ptrwg/m.go#L12
typedef Wgdef {
	chan update = [0] of {int};
	chan update_ack = [0] of {bool};
	chan wait = [0] of {int};
	int Counter = 0;}



init { 
	chan child_ValWG120 = [1] of {int}->
	run ValWG12(child_ValWG120)->
	run receiver(child_ValWG120)->
stop_process:skip
}

proctype ValWG12(chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	chan child_AnonymousValWG15130 = [1] of {int}->
	Wgdef wg->
	run wg_monitor(wg)->
	wg.update!1 /* Add(1)	/home/user/w-68e7afad/skel/lim_ptrwg/m.go:14:2 */->
	wg.update_ack?ok->
	assert(ok) /* Add(1)	/home/user/w-68e7afad/skel/lim_ptrwg/m.go:14:2 */->
	run AnonymousValWG1513(wg,child_AnonymousValWG15130)->
	run receiver(child_AnonymousValWG15130)->
	wg.wait?0 /* Wait()	/home/user/w-68e7afad/skel/lim_ptrwg/m.go:16:2 */->
	stop_process: skip->
	child!0
}
proctype AnonymousValWG1513(Wgdef wg;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	stop_process: skip->
	child!0
}

 /* ================================================================================== */
 /* ================================================================================== */
 /* ================================================================================== */ 
proctype wg_monitor(Wgdef wg) {
int i->
end: do
	:: wg.update?i ->
		wg.Counter = wg.Counter + i->
		wg.update_ack!(wg.Counter >= 0)
	:: wg.Counter == 0 ->
end1: if
		:: wg.update?i ->
			wg.Counter = wg.Counter + i->
			wg.update_ack!(wg.Counter >= 0)
		:: wg.wait!0->
	fi
od
}

proctype receiver(chan c) {
c?0
}

