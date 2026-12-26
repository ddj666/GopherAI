package rabbitmq

import (
	"GopherAI/internal/domain/external"
	"context"
)

// The consumer is deliberately unaware of database models and connections.
type Handler interface {
	Consume(context.Context, string, []byte) (external.Result, error)
}
