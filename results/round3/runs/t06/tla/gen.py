# writes one MC module + cfg per scenario
D=dict(Tasks='{"A"}',Edges='{}',Requested='{"A"}',Service='{}',NoPorts='{}',ReadyProbe='{}',LiveProbe='{}',Pol={},Sema='{}',RetNil='{}',CanFail='{}',CanOK='Tasks_',CanStall='{}',Blips='{}',WatchT='{}',MaxWatch='0',Sigint='FALSE',MaxRuns='2')
dia=dict(Tasks='{"P","Q","C"}',Edges='{<<"P","C">>,<<"Q","C">>}',Requested='{"C"}')
line=dict(Tasks='{"S","C"}',Edges='{<<"S","C">>}',Requested='{"C"}',Service='{"S"}',ReadyProbe='{"S"}',Pol={'S':'Always'},CanOK='{"C"}')
one=dict(Tasks='{"S"}',Requested='{"S"}',Service='{"S"}',CanOK='{}')
S={
 'gen':(dia,'ChildOnce','gen'),
 'noports':({**line,'NoPorts':'{"S"}'},'StartAfterReady','noports'),
 'stall':(dict(Tasks='{"S","J","C"}',Edges='{<<"S","C">>,<<"J","C">>}',Requested='{"C"}',Service='{"S"}',ReadyProbe='{"S"}',Pol={'S':'Always'},CanOK='{"J","C"}',CanStall='{"S"}'),'StartAfterReady','stall'),
 'blip':({**line,'Blips':'{"S"}'},'ChildOnce','blip'),
 'semint':(dict(Tasks='{"A","B"}',Requested='{"A","B"}',Sema='{"A","B"}',Sigint='TRUE'),'CancelNotFailure','sema'),
 'semwatch':(dict(Tasks='{"A","B"}',Requested='{"A","B"}',Sema='{"A","B"}',WatchT='{"B"}',MaxWatch='1'),'CancelNotFailure','sema'),
 'liveNever':({**one,'Tasks':'{"S","L"}','Requested':'{"S","L"}','LiveProbe':'{"S"}','ReadyProbe':'{"S"}','Pol':{'S':'Never'}},'ProbeFailureReported','live'),
 'liveAlways':({**one,'LiveProbe':'{"S"}','ReadyProbe':'{"S"}','Pol':{'S':'Always'},'MaxRuns':'3'},'ServiceRestarted','live'),
 'crash':({**one,'ReadyProbe':'{"S"}','CanFail':'{"S"}','Pol':{'S':'Always'},'MaxRuns':'3'},'RestartNotLost','probeend'),
 'staleFail':(dict(Tasks='{"S","L"}',Requested='{"S","L"}',Service='{"S"}',ReadyProbe='{"S"}',CanOK='{"S"}',Pol={'S':'Never'}),'NoStaleFail','probeend'),
 'staleExit':(dict(Tasks='{"S","L"}',Requested='{"S","L"}',Service='{"S"}',ReadyProbe='{"S"}',CanOK='{"S"}',Pol={'S':'Never'}),'SuccessStays','probeend'),
 'noportsTwice':({**line,'NoPorts':'{"S"}'},'ChildOnce','noports'),
 'staleReady':({**one,'ReadyProbe':'{"S"}','Pol':{'S':'Always'},'WatchT':'{"S"}','MaxWatch':'1'},'NoStaleReady','probeend'),
 'nil':({**one,'ReadyProbe':'{"S"}','RetNil':'{"S"}','Pol':{'S':'Always'},'Sigint':'TRUE'},'NoSuccessOnCancel','nil'),
 'svcexit':({**one,'ReadyProbe':'{"S"}','Pol':{'S':'OnFailure'}},'NoCompleteWhileRunning','svcexit'),
 'starve':(dict(Tasks='{"P","C"}',Edges='{<<"P","C">>}',Requested='{"C"}',Pol={'P':'Always'},MaxRuns='3'),'NotStarved','order'),
}
import re
for n,(o,inv,fix) in S.items():
  for v in ('bug','fix'):
    c={**D,**o}; m=f'MC_{n}_{v}'
    c['Fix']='{}' if v=='bug' else '{'+','.join(f'"{x}"' for x in fix.split(','))+'}'
    ts=re.findall(r'"(\w+)"',c['Tasks'])
    if c['CanOK']=='Tasks_': c['CanOK']=c['Tasks']
    pol=' @@ '.join(f'"{t}" :> "{c["Pol"].get(t,"Never")}"' for t in ts); c.pop('Pol'); c['PolicyT']=pol
    open(m+'.tla','w').write(f'---- MODULE {m} ----\nEXTENDS Sched\n'+''.join(f'c_{k} == {x}\n' for k,x in c.items())+'====\n')
    open(m+'.cfg','w').write('SPECIFICATION Spec\nCHECK_DEADLOCK FALSE\nCONSTANTS\n'+''.join(f' {k} <- c_{k}\n' for k in c)+f'INVARIANT {inv}\n')
