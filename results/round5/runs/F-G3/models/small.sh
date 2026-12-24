#!/bin/bash
cd "$(dirname "$0")"
./run.sh host_grace host_stop.pml -DP_GRACE
./run.sh host_exit host_stop.pml
./run.sh host_rerun host_stop.pml -DRERUN
./run.sh container_stop container_stop.pml
PANX="-a -f" ./run.sh k8s_delete k8s_delete.pml
./run.sh k8s_dup k8s_dup.pml
./run.sh sse_block sse_block.pml
./run.sh sse_block_ok sse_block.pml -DNODES=3
./run.sh sse_lost sse_lost.pml
./run.sh debounce debounce.pml
./run.sh fsnotify_err fsnotify_err.pml
./run.sh stall_early stall_timer.pml
./run.sh stall_never stall_timer.pml -DSTART=4
./run.sh dirskip dirskip.pml
./run.sh image_reuse image_reuse.pml
./run.sh tail_trunc tail_trunc.pml
sed -i '/^c_decl/d' fsync_devnull.pml; ./run.sh fsync_devnull fsync_devnull.pml; grep fsync= out/fsync_devnull/pan.txt
