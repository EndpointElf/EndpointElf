package main

import (
	"os"

	"example.com/st8shallowfirst/app"
	"example.com/st8shallowfirst/pkg/extra"
	"example.com/st8shallowfirst/pkg/shared"
)

func main() {
	_ = shared.X
	_ = extra.X
	deep := len(os.Args) > 1
	if deep {
		app.Run()
	} else {
		app.Deep()
	}
}
