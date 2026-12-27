package main

import (
	"example.com/rpcserve/pkg/extra"
	"example.com/rpcserve/pkg/rpc"
	"example.com/rpcserve/pkg/shared"
)

func main() {
	_ = shared.Name
	_ = extra.Name
	_ = rpc.New
}
