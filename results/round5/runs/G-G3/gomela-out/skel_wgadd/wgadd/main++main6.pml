// num_comm_params=0
// num_mand_comm_params=0
// num_opt_comm_params=0

// git_link=https://github.com//blob///home/user/w-68e7afad/skel/wgadd/m.go#L6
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
	chan child_Anonymousmain980 = [1] of {int}->
	Chandef ctx_ch->
	Wgdef wg->
	run wg_monitor(wg)->
	run sync_monitor(ctx_ch)->
	run Anonymousmain98(ctx_ch,wg,child_Anonymousmain980)->
	run receiver(child_Anonymousmain980)->
	ctx_ch.closing?closed /* Close	/home/user/w-68e7afad/skel/wgadd/m.go:16:2 */->
	assert(!closed) /* Close	/home/user/w-68e7afad/skel/wgadd/m.go:16:2 */->
	wg.wait?0 /* Wait()	/home/user/w-68e7afad/skel/wgadd/m.go:17:2 */->
	stop_process: skip->
	child!0
}
proctype Anonymousmain98(Chandef ctx_ch;Wgdef wg;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	chan child_AnonymousAnonymousmain91180 = [1] of {int}->
	wg.update!1 /* Add(1)	/home/user/w-68e7afad/skel/wgadd/m.go:10:3 */->
	wg.update_ack?ok->
	assert(ok) /* Add(1)	/home/user/w-68e7afad/skel/wgadd/m.go:10:3 */->
	run AnonymousAnonymousmain9118(ctx_ch,wg,child_AnonymousAnonymousmain91180)->
	run receiver(child_AnonymousAnonymousmain91180)->
	stop_process: skip->
	child!0
}
proctype AnonymousAnonymousmain9118(Chandef ctx_ch;Wgdef wg;chan child) {
	bool closed-> 
	bool ok-> 
	int i->
	bool state = true->
	int num_msgs->
	

	if /* Rcv	/home/user/w-68e7afad/skel/wgadd/m.go:12:4 */
	:: ctx_ch.deq?state,num_msgs /* 	/home/user/w-68e7afad/skel/wgadd/m.go:12:4 */->
	:: ctx_ch.sync?state /* 	/home/user/w-68e7afad/skel/wgadd/m.go:12:4 */ -> 
		ctx_ch.rcving!false
	fi->
	wg.update!-1 /* Done	/home/user/w-68e7afad/skel/wgadd/m.go:13:4 */->
	wg.update_ack?ok->
	assert(ok) /* Done()	/home/user/w-68e7afad/skel/wgadd/m.go:13:4 */->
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

