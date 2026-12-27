package main

import (
	"example.com/archdedup/app"
	"example.com/archdedup/pkg/extra"
	"example.com/archdedup/pkg/shared"
)

func main() {
	_ = shared.X
	_ = extra.X
	app.Run()
}
