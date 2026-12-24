/* server.go /logs handler keeps its offset; os.Create (run.go:520) truncates the file at each restart */
byte size, off, unread;
active proctype P() { size=3; off=3; /* client read run 1 */ size=0; /* restart */ size=2; unread=2;
  if :: off<size -> unread=0 :: else fi; assert(unread==0) }
