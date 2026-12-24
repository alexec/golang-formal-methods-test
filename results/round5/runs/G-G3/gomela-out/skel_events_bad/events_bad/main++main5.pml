// num_comm_params=0
// num_mand_comm_params=0
// num_opt_comm_params=0

// git_link=https://github.com//blob///home/user/w-68e7afad/skel/events_bad/m.go#L5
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
	Chandef stream_ch->
	

	if
	:: 2 > 0 -> 
		stream_ch.size = 2->
		run async_monitor(stream_ch)
	:: else -> 
		run sync_monitor(stream_ch)
	fi->
	

	if
	:: 0 != -2 && 3-1 != -3 -> 
				for(i : 0.. 3-1) {
			for11: skip->
			

			if /* Send	/home/user/w-68e7afad/skel/events_bad/m.go:8:3 */
			:: stream_ch.enq?ok -> 
				assert(ok) /* Send	/home/user/w-68e7afad/skel/events_bad/m.go:8:3 */
			:: stream_ch.sync!false -> 
				stream_ch.sending?ok->
				assert(ok) /* Send	/home/user/w-68e7afad/skel/events_bad/m.go:8:3 */
			fi->
			for11_end: skip
		}->
		for11_exit: skip
	:: else -> 
		do
		:: true -> 
			for10: skip->
			

			if /* Send	/home/user/w-68e7afad/skel/events_bad/m.go:8:3 */
			:: stream_ch.enq?ok -> 
				assert(ok) /* Send	/home/user/w-68e7afad/skel/events_bad/m.go:8:3 */
			:: stream_ch.sync!false -> 
				stream_ch.sending?ok->
				assert(ok) /* Send	/home/user/w-68e7afad/skel/events_bad/m.go:8:3 */
			fi->
			for10_end: skip
		:: true -> 
			break
		od->
		for10_exit: skip
	fi->
	

	if
	:: 0 != -2 && 3-1 != -3 -> 
				for(i : 0.. 3-1) {
			for21: skip->
			

			if /* Rcv	/home/user/w-68e7afad/skel/events_bad/m.go:11:3 */
			:: stream_ch.deq?state,num_msgs /* 	/home/user/w-68e7afad/skel/events_bad/m.go:11:3 */->
			:: stream_ch.sync?state /* 	/home/user/w-68e7afad/skel/events_bad/m.go:11:3 */ -> 
				stream_ch.rcving!false
			fi->
			for21_end: skip
		}->
		for21_exit: skip
	:: else -> 
		do
		:: true -> 
			for20: skip->
			

			if /* Rcv	/home/user/w-68e7afad/skel/events_bad/m.go:11:3 */
			:: stream_ch.deq?state,num_msgs /* 	/home/user/w-68e7afad/skel/events_bad/m.go:11:3 */->
			:: stream_ch.sync?state /* 	/home/user/w-68e7afad/skel/events_bad/m.go:11:3 */ -> 
				stream_ch.rcving!false
			fi->
			for20_end: skip
		:: true -> 
			break
		od->
		for20_exit: skip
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

