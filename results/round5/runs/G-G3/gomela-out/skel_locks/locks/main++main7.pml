// num_comm_params=0
// num_mand_comm_params=0
// num_opt_comm_params=0

// git_link=https://github.com//blob///home/user/w-68e7afad/skel/locks/m.go#L7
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
typedef Mutexdef {
	chan Lock = [0] of {bool};
	chan Unlock = [0] of {bool};
	chan RLock = [0] of {bool};
	chan RUnlock = [0] of {bool};
	int Counter = 0;}



init { 
	chan child_main70 = [1] of {int}->
	run main7(child_main70)->
	run receiver(child_main70)->
stop_process:skip
}

proctype main7(chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	chan child_Anonymousmain2291 = [1] of {int}->
	chan child_Anonymousmain1190 = [1] of {int}->
	Chandef events_ch->
	Chandef sema_ch->
	Mutexdef shared->
	run mutex_monitor(shared)->
	

	if
	:: 1 > 0 -> 
		sema_ch.size = 1->
		run async_monitor(sema_ch)
	:: else -> 
		run sync_monitor(sema_ch)
	fi->
	

	if
	:: 1 > 0 -> 
		events_ch.size = 1->
		run async_monitor(events_ch)
	:: else -> 
		run sync_monitor(events_ch)
	fi->
	run Anonymousmain119(sema_ch,events_ch,shared,child_Anonymousmain1190)->
	run receiver(child_Anonymousmain1190)->
	run Anonymousmain229(sema_ch,events_ch,shared,child_Anonymousmain2291)->
	run receiver(child_Anonymousmain2291)->
	

	if
	:: 0 != -2 && 4-1 != -3 -> 
				for(i : 0.. 4-1) {
			for11: skip->
			

			if /* Rcv	/home/user/w-68e7afad/skel/locks/m.go:34:3 */
			:: events_ch.deq?state,num_msgs /* 	/home/user/w-68e7afad/skel/locks/m.go:34:3 */->
			:: events_ch.sync?state /* 	/home/user/w-68e7afad/skel/locks/m.go:34:3 */ -> 
				events_ch.rcving!false
			fi->
			for11_end: skip
		}->
		for11_exit: skip
	:: else -> 
		do
		:: true -> 
			for10: skip->
			

			if /* Rcv	/home/user/w-68e7afad/skel/locks/m.go:34:3 */
			:: events_ch.deq?state,num_msgs /* 	/home/user/w-68e7afad/skel/locks/m.go:34:3 */->
			:: events_ch.sync?state /* 	/home/user/w-68e7afad/skel/locks/m.go:34:3 */ -> 
				events_ch.rcving!false
			fi->
			for10_end: skip
		:: true -> 
			break
		od->
		for10_exit: skip
	fi->
	stop_process: skip->
	child!0
}
proctype Anonymousmain119(Chandef sema_ch;Chandef events_ch;Mutexdef shared;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	Mutexdef node->
	run mutex_monitor(node)->
	node.Lock?ok /* Lock()	/home/user/w-68e7afad/skel/locks/m.go:13:3 */->
	assert(ok) /* Lock()	/home/user/w-68e7afad/skel/locks/m.go:13:3 */->
	shared.Lock?ok /* Lock()	/home/user/w-68e7afad/skel/locks/m.go:14:3 */->
	assert(ok) /* Lock()	/home/user/w-68e7afad/skel/locks/m.go:14:3 */->
	

	if /* Send	/home/user/w-68e7afad/skel/locks/m.go:15:3 */
	:: sema_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:15:3 */
	:: sema_ch.sync!false -> 
		sema_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:15:3 */
	fi->
	

	if /* Send	/home/user/w-68e7afad/skel/locks/m.go:16:3 */
	:: events_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:16:3 */
	:: events_ch.sync!false -> 
		events_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:16:3 */
	fi->
	

	if /* Rcv	/home/user/w-68e7afad/skel/locks/m.go:17:3 */
	:: sema_ch.deq?state,num_msgs /* 	/home/user/w-68e7afad/skel/locks/m.go:17:3 */->
	:: sema_ch.sync?state /* 	/home/user/w-68e7afad/skel/locks/m.go:17:3 */ -> 
		sema_ch.rcving!false
	fi->
	shared.Unlock?ok /* Unlock()	/home/user/w-68e7afad/skel/locks/m.go:18:3 */->
	assert(ok) /* Unlock()	/home/user/w-68e7afad/skel/locks/m.go:18:3 */->
	node.Unlock?ok /* Unlock()	/home/user/w-68e7afad/skel/locks/m.go:19:3 */->
	assert(ok) /* Unlock()	/home/user/w-68e7afad/skel/locks/m.go:19:3 */->
	

	if /* Send	/home/user/w-68e7afad/skel/locks/m.go:20:3 */
	:: events_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:20:3 */
	:: events_ch.sync!false -> 
		events_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:20:3 */
	fi->
	stop_process: skip->
	child!0
}
proctype Anonymousmain229(Chandef sema_ch;Chandef events_ch;Mutexdef shared;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	Mutexdef node->
	run mutex_monitor(node)->
	node.Lock?ok /* Lock()	/home/user/w-68e7afad/skel/locks/m.go:24:3 */->
	assert(ok) /* Lock()	/home/user/w-68e7afad/skel/locks/m.go:24:3 */->
	shared.Lock?ok /* Lock()	/home/user/w-68e7afad/skel/locks/m.go:25:3 */->
	assert(ok) /* Lock()	/home/user/w-68e7afad/skel/locks/m.go:25:3 */->
	

	if /* Send	/home/user/w-68e7afad/skel/locks/m.go:26:3 */
	:: sema_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:26:3 */
	:: sema_ch.sync!false -> 
		sema_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:26:3 */
	fi->
	

	if /* Send	/home/user/w-68e7afad/skel/locks/m.go:27:3 */
	:: events_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:27:3 */
	:: events_ch.sync!false -> 
		events_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:27:3 */
	fi->
	

	if /* Rcv	/home/user/w-68e7afad/skel/locks/m.go:28:3 */
	:: sema_ch.deq?state,num_msgs /* 	/home/user/w-68e7afad/skel/locks/m.go:28:3 */->
	:: sema_ch.sync?state /* 	/home/user/w-68e7afad/skel/locks/m.go:28:3 */ -> 
		sema_ch.rcving!false
	fi->
	shared.Unlock?ok /* Unlock()	/home/user/w-68e7afad/skel/locks/m.go:29:3 */->
	assert(ok) /* Unlock()	/home/user/w-68e7afad/skel/locks/m.go:29:3 */->
	node.Unlock?ok /* Unlock()	/home/user/w-68e7afad/skel/locks/m.go:30:3 */->
	assert(ok) /* Unlock()	/home/user/w-68e7afad/skel/locks/m.go:30:3 */->
	

	if /* Send	/home/user/w-68e7afad/skel/locks/m.go:31:3 */
	:: events_ch.enq?ok -> 
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:31:3 */
	:: events_ch.sync!false -> 
		events_ch.sending?ok->
		assert(ok) /* Send	/home/user/w-68e7afad/skel/locks/m.go:31:3 */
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

