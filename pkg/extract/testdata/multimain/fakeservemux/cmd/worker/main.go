package main

import (
	"example.com/fakeservemux/pkg/extra"
	"example.com/fakeservemux/pkg/jobs"
	"example.com/fakeservemux/pkg/shared"
)

func main() {
	_ = shared.Name
	_ = extra.Name
	_ = jobs.Run
}
