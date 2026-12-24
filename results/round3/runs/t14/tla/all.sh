#!/bin/bash
r=/home/user/w-40586cbb/tla/run.sh
both(){ L=$1; shift; bash $r $L-bug "$1" "$2" "$3" "Fixed=FALSE $4"; bash $r $L-ctl "$1" "$2" "$3" "Fixed=TRUE $4"; }
both reduction Reduction inv NoStartBeforeDeclaredDep
both stalljob Stall inv SucceededSticks 'Kind="job"'
both stallsvc Stall inv ReadySticks 'Kind="service"'
both gen Gen inv ChildRunsOnce
both hookmutex HookMutex dead deadlock 'HookKey="M"'
bash $r hookmutex-otherkey HookMutex dead deadlock 'Fixed=FALSE HookKey="N"'
both proberestart ProbeRestart inv FailedServiceRestarts 'Policy="Always" Crash=FALSE'
both probecrash ProbeRestart inv FailedServiceRestarts 'Policy="Always" Crash=TRUE'
both probenever ProbeRestart inv FailureIsReported 'Policy="Never" Crash=FALSE'
both blip ProbeCount inv ChildrenStartOnce 'HasPorts=TRUE FailT=3'
both portless ProbeCount inv ChildrenWaitForReady 'HasPorts=FALSE FailT=3'
both sema WaitCancel inv RerunDoesNotKillKit 'Lock="sema"'
both mutexwait WaitCancel inv ChildrenOnlyIfStarted 'Lock="mutex"'
both always AlwaysOrder inv ChildNotDropped
both ctrstop ContainerStop inv RestartedContainerSurvives
both grace HostStop inv GraceHonoured 'Desc="holds" Grace=3'
both orphan HostStop inv NoOrphanAfterRun 'Desc="redirected" Grace=3'
both debounce Debounce inv NewDirWatched
both k8sdel K8sDelete prop ShutdownEnds
both podonce PodOnce inv OneTail
both staleprobe StaleProbe inv NewRunNotReadyEarly
bash $r events101 EventsPrefill dead deadlock 'Nodes=101'
bash $r events100 EventsPrefill dead deadlock 'Nodes=100'
for i in PortRange PrintedPort LowerService LowerJobBlocks SubSecond CsvSpaces CsvLines TwoHostPorts SpecEnvHash LastLine Sanity; do bash $r cfg-$i Config inv $i; done
