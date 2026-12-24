# Writes the MC_*.tla / MC_*.cfg scenario files for Sched.tla
D=lambda e:'[t \\in Tasks |-> %s]'%e
no=D('FALSE'); never=D('"Never"'); isS=D('t = "s"')
sAlw=D('IF t = "s" THEN "Always" ELSE "Never"')
kid=D('IF t = "c" THEN {"s"} ELSE {}')
kid2=D('IF t = "c" THEN {"s","j"} ELSE {}')
def g(name,tasks,inv,fix,par=D('{}'),svc=no,pol=never,ports=no,probe=no,sem='{}',req=None,runs=2,w=0,c=0,s=0,f=0,p=0):
    for v,fx in (('','{}'),('Fixed',fix)):
        m='MC_'+name+v
        open(m+'.tla','w').write(f'---- MODULE {m} ----\nEXTENDS Sched\ncPar == {par}\ncSvc == {svc}\ncPol == {pol}\ncPorts == {ports}\ncProbe == {probe}\n====\n')
        open(m+'.cfg','w').write(f'SPECIFICATION Spec\nCONSTANTS\n Tasks = {tasks}\n Parents <- cPar\n Service <- cSvc\n Policy <- cPol\n HasPorts <- cPorts\n HasProbe <- cProbe\n SemTasks = {sem}\n Seats = 1\n Requested = {req or tasks}\n MaxRuns = {runs}\n NWatch = {w}\n NCrash = {c}\n NStall = {s}\n NFlap = {f}\n NProbeFail = {p}\n Fix = {fx}\nINVARIANT {inv}\nCHECK_DEADLOCK FALSE\n')
g('SemLeak','{"a"}','NoSemLeak','{"sem"}',sem='{"a"}',w=1)
g('SemFail','{"a","b"}','OnlyRealFailureExits','{"semfail","sem"}',sem='{"a","b"}',runs=3,w=1)
g('DoubleRun','{"a","b","c"}','OneExec','{"order"}',par=D('IF t = "c" THEN {"a","b"} ELSE {}'),req='{"c"}',runs=4)
S=dict(svc=isS,pol=sAlw,ports=isS,probe=isS)
g('StallBlocked','{"s","j","c"}','ParentsReady','{"stall","unstall","order"}',par=kid2,s=1,runs=4,**S)
g('Unstall','{"s"}','RunningMeansReady','{"unstall"}',s=1,runs=1,**S)
g('RestartOrder','{"s","c"}','NoLostChild','{"restart","order"}',par=kid,pol=sAlw,runs=3)
g('ProbeRestart','{"s"}','AlwaysRestarted','{"live"}',p=1,runs=2,**S)
g('ProbeNoPorts','{"s","c"}','ParentsReady','{"probe","order"}',par=kid,svc=isS,pol=sAlw,probe=isS,runs=3)
g('Flap','{"s","c"}','OneExec','{"flap","order"}',par=kid,f=1,runs=3,**S)
g('SvcNever','{"s"}','CompletedMeansDone','{"svcnever"}',svc=isS,runs=1)
g('StaleProbe','{"s"}','RunningMeansReady','{"stale"}',w=1,runs=2,**S)
g('PendingRun','{"a"}','NoStaleExec','{"pend"}',w=2,runs=3)

# isolation variants: <base>, new name, replacements in the cfg
def iso(base,name,*reps):
    t=open(f'MC_{base}.cfg').read()
    for a,b in reps:
        assert a in t; t=t.replace(a,b)
    open(f'MC_{name}.cfg','w').write(t)
    open(f'MC_{name}.tla','w').write(open(f'MC_{base}.tla').read().replace('MC_'+base,'MC_'+name))
iso('StallBlocked','StallBlockedIso',('Fix = {}','Fix = {"unstall","order"}'))
iso('StallBlocked','StallBlockedNoStall',('NStall = 1','NStall = 0'))
iso('Flap','FlapNoFlap',('NFlap = 1','NFlap = 0'))
iso('RestartOrder','RestartOrderIso',('Fix = {}','Fix = {"order"}'))
iso('SemFail','SemFailNoWatch',('NWatch = 1','NWatch = 0'))
