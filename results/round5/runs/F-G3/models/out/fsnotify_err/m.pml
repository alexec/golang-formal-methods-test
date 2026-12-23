/* run.go:152-188 never reads watcher.Errors; fsnotify sends on an unbuffered channel (backend_inotify.go:157,179,435) */
chan Events=[0] of {byte}; chan Errors=[0] of {byte}; bool sent, got;
active proctype Inotify() { if :: true -> Errors!1 /* queue overflow */ :: true -> skip fi; Events!7; sent=1 }
active proctype Watch() { Events?_; got=1 }
