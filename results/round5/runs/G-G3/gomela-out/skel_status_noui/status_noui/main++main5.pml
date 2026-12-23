// num_comm_params=0
// num_mand_comm_params=0
// num_opt_comm_params=0

// git_link=https://github.com//blob///home/user/w-68e7afad/skel/status_noui/m.go#L5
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
	chan child_Anonymousmain1561 = [1] of {int}->
	chan child_Anonymousmain870 = [1] of {int}->
	Chandef events_ch->
	Chandef status_ch->
	

	if
	:: 1 > 0 -> 
		status_ch.size = 1->
		run async_monitor(status_ch)
	:: else -> 
		run sync_monitor(status_ch)
	fi->
	

	if
	:: 1 > 0 -> 
		events_ch.size = 1->
		run async_monitor(events_ch)
	:: else -> 
		run sync_monitor(events_ch)
	fi->
	run Anonymousmain87(events_ch,status_ch,child_Anonymousmain870)->
	run receiver(child_Anonymousmain870)->
	run Anonymousmain156(status_ch,events_ch,child_Anonymousmain1561)->
	run receiver(child_Anonymousmain1561)->
	

	if
	:: 0 != -2 && 3-1 != -3 -> 
				for(i : 0.. 3-1) {
			for31: skip->
			

			if /* Rcv	/home/user/w-68e7afad/skel/status_noui/m.go:20:3 */
			:: events_ch.deq?state,num_msgs /* 	/home/user/w-68e7afad/skel/status_noui/m.go:20:3 */->
			:: events_ch.sync?state /* 	/home/user/w-68e7afad/skel/status_noui/m.go:20:3 */ -> 
				events_ch.rcving!false
			fi->
			for31_end: skip
		}->
		for31_exit: skip
	:: else -> 
		do
		:: true -> 
			for30: skip->
			

			if /* Rcv	/home/user/w-68e7afad/skel/status_noui/m.go:20:3 */
			:: events_ch.deq?state,num_msgs /* 	/home/user/w-68e7afad/skel/status_noui/m.go:20:3 */->
			:: events_ch.sync?state /* 	/home/user/w-68e7afad/skel/status_noui/m.go:20:3 */ -> 
				events_ch.rcving!false
			fi->
			for30_end: skip
		:: true -> 
			break
		od->
		for30_exit: skip
	fi->
	stop_process: skip->
	child!0
}
proctype Anonymousmain87(Chandef events_ch;Chandef status_ch;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	

	if
	:: 0 != -2 && 3-1 != -3 -> 
				for(i : 0.. 3-1) {
			for11: skip->
			

			if /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:10:4 */
			:: status_ch.enq?ok -> 
				assert(ok) /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:10:4 */
			:: status_ch.sync!false -> 
				status_ch.sending?ok->
				assert(ok) /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:10:4 */
			fi->
			

			if /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:11:4 */
			:: events_ch.enq?ok -> 
				assert(ok) /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:11:4 */
			:: events_ch.sync!false -> 
				events_ch.sending?ok->
				assert(ok) /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:11:4 */
			fi->
			for11_end: skip
		}->
		for11_exit: skip
	:: else -> 
		do
		:: true -> 
			for10: skip->
			

			if /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:10:4 */
			:: status_ch.enq?ok -> 
				assert(ok) /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:10:4 */
			:: status_ch.sync!false -> 
				status_ch.sending?ok->
				assert(ok) /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:10:4 */
			fi->
			

			if /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:11:4 */
			:: events_ch.enq?ok -> 
				assert(ok) /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:11:4 */
			:: events_ch.sync!false -> 
				events_ch.sending?ok->
				assert(ok) /* Send	/home/user/w-68e7afad/skel/status_noui/m.go:11:4 */
			fi->
			for10_end: skip
		:: true -> 
			break
		od->
		for10_exit: skip
	fi->
	status_ch.closing?closed /* Close	/home/user/w-68e7afad/skel/status_noui/m.go:13:3 */->
	assert(!closed) /* Close	/home/user/w-68e7afad/skel/status_noui/m.go:13:3 */->
	stop_process: skip->
	child!0
}
proctype Anonymousmain156(Chandef status_ch;Chandef events_ch;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	do
	:: true -> 
		num_msgs = 0->
		

		if /* Range	/home/user/w-68e7afad/skel/status_noui/m.go:16:3 */
		:: status_ch.deq?state,num_msgs->
		:: status_ch.sync?state -> 
			status_ch.rcving!false
		fi->
		

		if
		:: state && num_msgs <= 0 -> 
			break
		:: else -> 
			for20: skip->
			for20_end: skip
		fi
	od->
	for20_exit: skip->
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

