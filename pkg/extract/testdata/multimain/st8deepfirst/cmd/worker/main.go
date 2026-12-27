package main

import (
	"os"

	"example.com/st8deepfirst/app"
	"example.com/st8deepfirst/pkg/extra"
	"example.com/st8deepfirst/pkg/shared"
)

func main() {
	_ = shared.X
	_ = extra.X
	deep := len(os.Args) > 1
	if deep {
		app.Deep()
	} else {
		app.Run()
	}
}
