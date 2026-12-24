// num_comm_params=0
// num_mand_comm_params=0
// num_opt_comm_params=0

// git_link=https://github.com//blob///home/user/w-68e7afad/skel/watch_ok/m.go#L3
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
	chan child_main30 = [1] of {int}->
	run main3(child_main30)->
	run receiver(child_main30)->
stop_process:skip
}

proctype main3(chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	chan child_Anonymousmain640 = [1] of {int}->
	Chandef errs_ch->
	Chandef events_ch->
	run sync_monitor(events_ch)->
	run sync_monitor(errs_ch)->
	run Anonymousmain64(events_ch,errs_ch,child_Anonymousmain640)->
	run receiver(child_Anonymousmain640)->
	

	if
	:: 0 != -2 && 2-1 != -3 -> 
				for(i : 0.. 2-1) {
			for12: skip->
			do /* Select	/home/user/w-68e7afad/skel/watch_ok/m.go:11:3 */
			:: events_ch.deq?state,num_msgs -> 
				break
			:: events_ch.sync?state -> 
				events_ch.rcving!false->
				break
			:: errs_ch.deq?state,num_msgs -> 
				break
			:: errs_ch.sync?state -> 
				errs_ch.rcving!false->
				break
			od->
			for13_exit: skip->
			for13_end: skip->
			for12_end: skip
		}->
		for12_exit: skip
	:: else -> 
		do
		:: true -> 
			for10: skip->
			do /* Select	/home/user/w-68e7afad/skel/watch_ok/m.go:11:3 */
			:: events_ch.deq?state,num_msgs -> 
				break
			:: events_ch.sync?state -> 
				events_ch.rcving!false->
				break
			:: errs_ch.deq?state,num_msgs -> 
				break
			:: errs_ch.sync?state -> 
				errs_ch.rcving!false->
				break
			od->
			for11_exit: skip->
			for11_end: skip->
			for10_end: skip
		:: true -> 
			break
		od->
		for10_exit: skip
	fi->
	stop_process: skip->
	child!0
}
proctype Anonymousmain64(Chandef events_ch;Chandef errs_ch;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	

	if /* Send	/home/user/w-68e7afad/skel/watch_ok/m.go:7:3 */
	:: errs_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/watch_ok/m.go:7:3 */
	:: errs_ch.sync!false -> 
		errs_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/watch_ok/m.go:7:3 */
	fi->
	

	if /* Send	/home/user/w-68e7afad/skel/watch_ok/m.go:8:3 */
	:: events_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/watch_ok/m.go:8:3 */
	:: events_ch.sync!false -> 
		events_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/watch_ok/m.go:8:3 */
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

