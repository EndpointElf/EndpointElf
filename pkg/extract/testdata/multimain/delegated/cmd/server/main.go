package main

import (
	"example.com/delegated/app"
	"example.com/delegated/pkg/api"
	"example.com/delegated/pkg/postal"
)

func main() {
	_ = postal.Parse
	_ = api.Search
	app.Run()
}
