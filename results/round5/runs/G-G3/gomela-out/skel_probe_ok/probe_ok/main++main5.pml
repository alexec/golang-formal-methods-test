// num_comm_params=0
// num_mand_comm_params=0
// num_opt_comm_params=0

// git_link=https://github.com//blob///home/user/w-68e7afad/skel/probe_ok/m.go#L5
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



init { 
	chan child_main50 = [1] of {int}->
	run main5(child_main50)->
	run receiver(child_main50)->
stop_process:skip
}

proctype main5(chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	chan child_Anonymousmain1562 = [1] of {int}->
	chan child_Anonymousmain1281 = [1] of {int}->
	chan child_Anonymousmain960 = [1] of {int}->
	Chandef timer_ch->
	Chandef ctx_ch->
	Chandef restart_ch->
	run sync_monitor(restart_ch)->
	run sync_monitor(ctx_ch)->
	

	if
	:: 1 > 0 -> 
		timer_ch.size = 1->
		run async_monitor(timer_ch)
	:: else -> 
		run sync_monitor(timer_ch)
	fi->
	run Anonymousmain96(restart_ch,ctx_ch,timer_ch,child_Anonymousmain960)->
	run receiver(child_Anonymousmain960)->
	run Anonymousmain128(timer_ch,restart_ch,ctx_ch,child_Anonymousmain1281)->
	run receiver(child_Anonymousmain1281)->
	run Anonymousmain156(restart_ch,ctx_ch,timer_ch,child_Anonymousmain1562)->
	run receiver(child_Anonymousmain1562)->
	

	if /* Rcv	/home/user/w-68e7afad/skel/probe_ok/m.go:23:2 */
	:: restart_ch.deq?state,num_msgs /* 	/home/user/w-68e7afad/skel/probe_ok/m.go:23:2 */->
	:: restart_ch.sync?state /* 	/home/user/w-68e7afad/skel/probe_ok/m.go:23:2 */ -> 
		restart_ch.rcving!false
	fi->
	stop_process: skip->
	child!0
}
proctype Anonymousmain96(Chandef restart_ch;Chandef ctx_ch;Chandef timer_ch;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	ctx_ch.closing?closed /* Close	/home/user/w-68e7afad/skel/probe_ok/m.go:10:3 */->
	assert(!closed) /* Close	/home/user/w-68e7afad/skel/probe_ok/m.go:10:3 */->
	stop_process: skip->
	child!0
}
proctype Anonymousmain128(Chandef timer_ch;Chandef restart_ch;Chandef ctx_ch;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	

	if /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:13:3 */
	:: timer_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:13:3 */
	:: timer_ch.sync!false -> 
		timer_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:13:3 */
	fi->
	stop_process: skip->
	child!0
}
proctype Anonymousmain156(Chandef restart_ch;Chandef ctx_ch;Chandef timer_ch;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	do /* Select	/home/user/w-68e7afad/skel/probe_ok/m.go:16:3 */
	:: ctx_ch.deq?state,num_msgs -> 
		

		if /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:18:4 */
		:: restart_ch.enq?ok -> 
			assert(ok) /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:18:4 */
		:: restart_ch.sync!false -> 
			restart_ch.sending?ok->
			assert(ok) /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:18:4 */
		fi->
		break
	:: ctx_ch.sync?state -> 
		ctx_ch.rcving!false->
		

		if /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:18:4 */
		:: restart_ch.enq?ok -> 
			assert(ok) /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:18:4 */
		:: restart_ch.sync!false -> 
			restart_ch.sending?ok->
			assert(ok) /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:18:4 */
		fi->
		break
	:: timer_ch.deq?state,num_msgs -> 
		

		if /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:20:4 */
		:: restart_ch.enq?ok -> 
			assert(ok) /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:20:4 */
		:: restart_ch.sync!false -> 
			restart_ch.sending?ok->
			assert(ok) /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:20:4 */
		fi->
		break
	:: timer_ch.sync?state -> 
		timer_ch.rcving!false->
		

		if /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:20:4 */
		:: restart_ch.enq?ok -> 
			assert(ok) /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:20:4 */
		:: restart_ch.sync!false -> 
			restart_ch.sending?ok->
			assert(ok) /* Send	/home/user/w-68e7afad/skel/probe_ok/m.go:20:4 */
		fi->
		break
	od->
	for10_exit: skip->
	for10_end: skip->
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

proctype receiver(chan c) {
c?0
}

