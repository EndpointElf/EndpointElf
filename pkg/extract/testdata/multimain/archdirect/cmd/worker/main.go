package main

import (
	"example.com/archdirect/app"
	"example.com/archdirect/pkg/extra"
	"example.com/archdirect/pkg/shared"
)

func main() {
	_ = shared.X
	_ = extra.X
	app.Run()
}
