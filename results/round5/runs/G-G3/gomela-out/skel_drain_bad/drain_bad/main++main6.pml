// num_comm_params=0
// num_mand_comm_params=0
// num_opt_comm_params=0

// git_link=https://github.com//blob///home/user/w-68e7afad/skel/drain_bad/m.go#L6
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



init { 
	chan child_main60 = [1] of {int}->
	run main6(child_main60)->
	run receiver(child_main60)->
stop_process:skip
}

proctype main6(chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	chan child_Anonymousmain1571 = [1] of {int}->
	chan child_Anonymousmain1170 = [1] of {int}->
	Wgdef wg->
	Chandef drained_ch->
	Chandef events_ch->
	run sync_monitor(events_ch)->
	run sync_monitor(drained_ch)->
	run wg_monitor(wg)->
	wg.update!1 /* Add(1)	/home/user/w-68e7afad/skel/drain_bad/m.go:10:2 */->
	wg.update_ack?ok->
	assert(ok) /* Add(1)	/home/user/w-68e7afad/skel/drain_bad/m.go:10:2 */->
	run Anonymousmain117(events_ch,drained_ch,wg,child_Anonymousmain1170)->
	run receiver(child_Anonymousmain1170)->
	run Anonymousmain157(events_ch,drained_ch,wg,child_Anonymousmain1571)->
	run receiver(child_Anonymousmain1571)->
	wg.wait?0 /* Wait()	/home/user/w-68e7afad/skel/drain_bad/m.go:24:2 */->
	drained_ch.closing?closed /* Close	/home/user/w-68e7afad/skel/drain_bad/m.go:25:2 */->
	assert(!closed) /* Close	/home/user/w-68e7afad/skel/drain_bad/m.go:25:2 */->
	stop_process: skip->
	child!0
}
proctype Anonymousmain117(Chandef events_ch;Chandef drained_ch;Wgdef wg;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	wg.update!-1 /* Done	/home/user/w-68e7afad/skel/drain_bad/m.go:12:3 */->
	wg.update_ack?ok->
	assert(ok) /* Done()	/home/user/w-68e7afad/skel/drain_bad/m.go:12:3 */->
	

	if /* Send	/home/user/w-68e7afad/skel/drain_bad/m.go:13:3 */
	:: events_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/drain_bad/m.go:13:3 */
	:: events_ch.sync!false -> 
		events_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/drain_bad/m.go:13:3 */
	fi->
	stop_process: skip->
	child!0
}
proctype Anonymousmain157(Chandef events_ch;Chandef drained_ch;Wgdef wg;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	do
	:: true -> 
		for10: skip->
		do /* Select	/home/user/w-68e7afad/skel/drain_bad/m.go:17:4 */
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
		od->
		for11_exit: skip->
		for11_end: skip->
		for10_end: skip
	od->
	for10_exit: skip->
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

proctype receiver(chan c) {
c?0
}

