module example.com/serverworker

go 1.22

require github.com/gorilla/mux v0.0.0

replace github.com/gorilla/mux => ./muxstub
