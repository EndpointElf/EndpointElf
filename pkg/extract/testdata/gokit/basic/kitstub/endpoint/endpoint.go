package endpoint

import "context"

// Endpoint is the go-kit endpoint signature.
type Endpoint func(ctx context.Context, request interface{}) (response interface{}, err error)
