// num_comm_params=1
// num_mand_comm_params=1
// num_opt_comm_params=0

// git_link=https://github.com//blob///home/user/w-68e7afad/skel/lim_nestedgo/m.go#L5
#define def_var_n  ?? // mand n line 5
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
	chan child_RunLike50 = [1] of {int}->
	run RunLike5(def_var_n,child_RunLike50)->
	run receiver(child_RunLike50)->
stop_process:skip
}

proctype RunLike5(int var_n;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	chan child_AnonymousRunLike760 = [1] of {int}->
	Chandef events_ch->
	

	if
	:: var_n*2 > 0 -> 
		events_ch.size = var_n*2->
		run async_monitor(events_ch)
	:: else -> 
		run sync_monitor(events_ch)
	fi->
	run AnonymousRunLike76(events_ch,child_AnonymousRunLike760)->
	run receiver(child_AnonymousRunLike760)->
	do
	:: true -> 
		for10: skip->
		do /* Select	/home/user/w-68e7afad/skel/lim_nestedgo/m.go:9:3 */
		:: true -> 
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
proctype AnonymousRunLike76(Chandef events_ch;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	

	if /* Send	/home/user/w-68e7afad/skel/lim_nestedgo/m.go:7:14 */
	:: events_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/lim_nestedgo/m.go:7:14 */
	:: events_ch.sync!false -> 
		events_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/lim_nestedgo/m.go:7:14 */
	fi->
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

