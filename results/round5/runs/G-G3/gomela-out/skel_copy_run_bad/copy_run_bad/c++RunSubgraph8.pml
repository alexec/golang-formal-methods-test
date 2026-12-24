// num_comm_params=0
// num_mand_comm_params=0
// num_opt_comm_params=0

// git_link=https://github.com//blob///home/user/w-68e7afad/skel/copy_run_bad/m.go#L8
#define ub_for29_2  ??
typedef Chandef {
	chan sync = [0] of {bool};
	chan enq = [0] of {bool};
	chan deq = [0] of {bool,bool};
	chan sending = [0] of {bool};
	chan rcving = [0] of {bool};
	chan closing = [0] of {bool};
	int size = 0;
	int num_msgs = 0;
	bool closed = false;
}
typedef Wgdef {
	chan update = [0] of {int};
	chan update_ack = [0] of {bool};
	chan wait = [0] of {int};
	int Counter = 0;}
typedef Mutexdef {
	chan Lock = [0] of {bool};
	chan Unlock = [0] of {bool};
	chan RLock = [0] of {bool};
	chan RUnlock = [0] of {bool};
	int Counter = 0;}



init { 
	chan child_RunSubgraph80 = [1] of {int}->
	run RunSubgraph8(child_RunSubgraph80)->
	run receiver(child_RunSubgraph80)->
stop_process:skip
}

proctype RunSubgraph8(chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	chan child_AnonymousRunSubgraph3493 = [1] of {int}->
	chan child_AnonymousRunSubgraph3494 = [1] of {int}->
	chan child_AnonymousRunSubgraph2091 = [1] of {int}->
	chan child_AnonymousRunSubgraph1690 = [1] of {int}->
	Mutexdef node->
	Wgdef wg->
	Chandef ctx_ch->
	Chandef drained_ch->
	Chandef status_ch->
	Chandef events_ch->
	

	if
	:: 2 > 0 -> 
		events_ch.size = 2->
		run async_monitor(events_ch)
	:: else -> 
		run sync_monitor(events_ch)
	fi->
	

	if
	:: 1 > 0 -> 
		status_ch.size = 1->
		run async_monitor(status_ch)
	:: else -> 
		run sync_monitor(status_ch)
	fi->
	run sync_monitor(drained_ch)->
	run sync_monitor(ctx_ch)->
	run wg_monitor(wg)->
	run mutex_monitor(node)->
	wg.update!2 /* Add(2)	/home/user/w-68e7afad/skel/copy_run_bad/m.go:15:2 */->
	wg.update_ack?ok->
	assert(ok) /* Add(2)	/home/user/w-68e7afad/skel/copy_run_bad/m.go:15:2 */->
	run AnonymousRunSubgraph169(events_ch,status_ch,drained_ch,ctx_ch,wg,node,child_AnonymousRunSubgraph1690)->
	run receiver(child_AnonymousRunSubgraph1690)->
		for(i : 0.. 2-1) {
		for10: skip->
		run AnonymousRunSubgraph209(events_ch,status_ch,drained_ch,ctx_ch,wg,node,child_AnonymousRunSubgraph2091)->
		run receiver(child_AnonymousRunSubgraph2091)->
		for10_end: skip
	}->
	for10_exit: skip->
		for(i : 0.. ub_for29_2-1) {
		for20: skip->
		do /* Select	/home/user/w-68e7afad/skel/copy_run_bad/m.go:30:3 */
		:: events_ch.deq?state,num_msgs -> 
			break
		:: events_ch.sync?state -> 
			events_ch.rcving!false->
			break
		:: status_ch.deq?state,num_msgs -> 
			break
		:: status_ch.sync?state -> 
			status_ch.rcving!false->
			break
		:: ctx_ch.deq?state,num_msgs -> 
			run AnonymousRunSubgraph349(events_ch,status_ch,drained_ch,ctx_ch,wg,node,child_AnonymousRunSubgraph3493)->
			run receiver(child_AnonymousRunSubgraph3493)->
			wg.wait?0 /* Wait()	/home/user/w-68e7afad/skel/copy_run_bad/m.go:44:4 */->
			drained_ch.closing?closed /* Close	/home/user/w-68e7afad/skel/copy_run_bad/m.go:45:4 */->
			assert(!closed) /* Close	/home/user/w-68e7afad/skel/copy_run_bad/m.go:45:4 */->
			goto stop_process
		:: ctx_ch.sync?state -> 
			ctx_ch.rcving!false->
			run AnonymousRunSubgraph349(events_ch,status_ch,drained_ch,ctx_ch,wg,node,child_AnonymousRunSubgraph3494)->
			run receiver(child_AnonymousRunSubgraph3494)->
			wg.wait?0 /* Wait()	/home/user/w-68e7afad/skel/copy_run_bad/m.go:44:4 */->
			drained_ch.closing?closed /* Close	/home/user/w-68e7afad/skel/copy_run_bad/m.go:45:4 */->
			assert(!closed) /* Close	/home/user/w-68e7afad/skel/copy_run_bad/m.go:45:4 */->
			goto stop_process
		od->
		for21_exit: skip->
		for21_end: skip->
		for20_end: skip
	}->
	for20_exit: skip->
	stop_process: skip->
	child!0
}
proctype AnonymousRunSubgraph169(Chandef events_ch;Chandef status_ch;Chandef drained_ch;Chandef ctx_ch;Wgdef wg;Mutexdef node;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	ctx_ch.closing?closed /* Close	/home/user/w-68e7afad/skel/copy_run_bad/m.go:17:3 */->
	assert(!closed) /* Close	/home/user/w-68e7afad/skel/copy_run_bad/m.go:17:3 */->
	stop_process: skip->
	child!0
}
proctype AnonymousRunSubgraph209(Chandef events_ch;Chandef status_ch;Chandef drained_ch;Chandef ctx_ch;Wgdef wg;Mutexdef node;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	node.Lock?ok /* Lock()	/home/user/w-68e7afad/skel/copy_run_bad/m.go:21:4 */->
	assert(ok) /* Lock()	/home/user/w-68e7afad/skel/copy_run_bad/m.go:21:4 */->
	

	if /* Send	/home/user/w-68e7afad/skel/copy_run_bad/m.go:22:4 */
	:: status_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/copy_run_bad/m.go:22:4 */
	:: status_ch.sync!false -> 
		status_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/copy_run_bad/m.go:22:4 */
	fi->
	

	if /* Send	/home/user/w-68e7afad/skel/copy_run_bad/m.go:23:4 */
	:: events_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/copy_run_bad/m.go:23:4 */
	:: events_ch.sync!false -> 
		events_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/copy_run_bad/m.go:23:4 */
	fi->
	node.Unlock?ok /* Unlock()	/home/user/w-68e7afad/skel/copy_run_bad/m.go:24:4 */->
	assert(ok) /* Unlock()	/home/user/w-68e7afad/skel/copy_run_bad/m.go:24:4 */->
	wg.update!-1 /* Done	/home/user/w-68e7afad/skel/copy_run_bad/m.go:25:4 */->
	wg.update_ack?ok->
	assert(ok) /* Done()	/home/user/w-68e7afad/skel/copy_run_bad/m.go:25:4 */->
	

	if /* Send	/home/user/w-68e7afad/skel/copy_run_bad/m.go:26:4 */
	:: events_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/copy_run_bad/m.go:26:4 */
	:: events_ch.sync!false -> 
		events_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/copy_run_bad/m.go:26:4 */
	fi->
	stop_process: skip->
	child!0
}
proctype AnonymousRunSubgraph349(Chandef events_ch;Chandef status_ch;Chandef drained_ch;Chandef ctx_ch;Wgdef wg;Mutexdef node;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	do
	:: true -> 
		for22: skip->
		do /* Select	/home/user/w-68e7afad/skel/copy_run_bad/m.go:36:6 */
		:: drained_ch.deq?state,num_msgs -> 
			goto stop_process
		:: drained_ch.sync?state -> 
			drained_ch.rcving!false->
			goto stop_process
		:: events_ch.deq?state,num_msgs -> 
			break
		:: events_ch.sync?state -> 
			events_ch.rcving!false->
			break
		:: status_ch.deq?state,num_msgs -> 
			break
		:: status_ch.sync?state -> 
			status_ch.rcving!false->
			break
		od->
		for23_exit: skip->
		for23_end: skip->
		for22_end: skip
	od->
	for22_exit: skip->
	stop_process: skip->
	child!0
}

 /* ================================================================================== */
 /* ================================================================================== */
 /* ================================================================================== */ 
proctype async_monitor(Chandef ch) {
do
:: true ->
if
:: ch.closed -> 
end: if
  :: ch.num_msgs > 0 -> // cannot send on closed channel
    end4: if
    :: ch.enq!false-> // cannot send on closed channel
    :: ch.closing!true -> // cannot close twice a channel
    :: ch.rcving?false->
    :: ch.sending!false -> // sending state of channel (closed)
    :: ch.deq!true,ch.num_msgs -> 
  		 ch.num_msgs = ch.num_msgs - 1
    fi->
  :: else ->    end5: if
    :: ch.enq!false-> // cannot send on closed channel
    :: ch.closing!true -> // cannot close twice a channel
    :: ch.rcving?false->
    :: ch.sending!false -> // sending state of channel (closed)
    :: ch.sync!true-> 
    fi->
  fi->
:: else ->
	if
	:: ch.num_msgs == ch.size ->
		end1: if
		  :: ch.deq!false,ch.num_msgs ->
		    ch.num_msgs = ch.num_msgs - 1
		  :: ch.closing!false -> // closing the channel
		    ch.closed = true
		   :: ch.rcving?false ->
 		    ch.sending!true->
		fi->
	:: ch.num_msgs == 0 -> 
end2:		if
		:: ch.enq!true -> // a message has been received
			ch.num_msgs = ch.num_msgs + 1
		:: ch.closing!false -> // closing the channel
			ch.closed = true
		:: ch.rcving?false ->
 		    ch.sending!true->
		fi->
		:: else -> 
		end3: if
		  :: ch.enq!true->
		     ch.num_msgs = ch.num_msgs + 1
		  :: ch.deq!false,ch.num_msgs->
		     ch.num_msgs = ch.num_msgs - 1
		  :: ch.closing!false -> // closing the channel
		     ch.closed = true
		  :: ch.rcving?false ->
 		    ch.sending!true->
		fi->
	fi->
fi->
od->
}

proctype sync_monitor(Chandef ch) {
do
:: true->
if
:: ch.closed ->
end: if
  :: ch.enq!false-> // cannot send on closed channel
  :: ch.closing!true -> // cannot close twice a channel
  :: ch.sending!false -> // sending state of channel (closed)
  :: ch.rcving?false->
  :: ch.sync!true-> // can always receive on a closed chan
  fi->
:: else -> 
end1: if
    :: ch.rcving?false ->
       ch.sending!true->
    :: ch.closing!false ->
      ch.closed = true
    fi->
fi->
od->
stop_process: skip
}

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

proctype mutex_monitor(Mutexdef m) {
bool locked = false->
end: do
:: true ->
	if
	:: m.Counter > 0 ->
		if 
		:: m.RUnlock!true -> 
			m.Counter = m.Counter - 1->
		:: m.RLock!true -> 
			m.Counter = m.Counter + 1->
		fi->
	:: locked ->
		m.Unlock!true->
		locked = false->
	:: else ->	 end1:	if
		:: m.Unlock!false ->
		:: m.Lock!true ->
			locked =true->
		:: m.RUnlock!false ->
		:: m.RLock!true ->
			m.Counter = m.Counter + 1->
		fi->
	fi->
od
}

proctype receiver(chan c) {
c?0
}

