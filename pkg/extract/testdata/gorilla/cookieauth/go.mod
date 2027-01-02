module example.com/cookieauth

go 1.22

require (
	github.com/gorilla/mux v1.8.1
	github.com/gorilla/sessions v1.4.0
)

replace github.com/gorilla/sessions => ./sessionstub
