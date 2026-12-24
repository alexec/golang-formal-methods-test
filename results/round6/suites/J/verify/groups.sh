# The functions that are sliced out and translated together, and the proof files about them.
group types "Types" \
  verified/phase:Blocked verified/hook:ForTask verified/hook:ForGraph \
  types:EnvVar.String types:Port.GetHostPort types:Task.GetType types:Task.GetOnSuccess \
  types:Task.GetOnFailure types:Task.HasMutex types:Task.Validate types:Task.GetReadinessProbe \
  types:Task.GetLivenessProbe types:Task.GetRestartPolicy types:Task.GetCommand \
  types:Task.GetStalledTimeout types:Probe.GetInitialDelay types:Probe.GetPeriod \
  types:Probe.GetFailureThreshold types:Probe.GetSuccessThreshold types:Ports.Len types:Ports.Less types:Ports.Swap \
  types:Spec.GetTerminationGracePeriod &
group graph "Node Dag" \
  .:TaskNode.setStatus .:TaskNode.markStalled .:TaskNode.unstall .:TaskNode.nextGen \
  .:TaskNode.getGen .:TaskNode.getPhase .:TaskNode.getMessage .:TaskNode.setCancel \
  .:TaskNode.doCancel .:TaskNode.blocked .:dispatches.fresh .:dispatches.record .:DAG.Subgraph \
  .:DAG.AddNode .:DAG.AddEdge .:NewDAG &
