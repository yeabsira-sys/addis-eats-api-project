package main

import (
	"context"
	"time"
)

// background submits work to the bounded worker pool. The task gets its own
// context so it can finish even after the HTTP response has been delivered.
// A full queue is logged and dropped; it never blocks the request.
func (app *application) background(fn func(ctx context.Context)) {
	ok := app.pool.Submit(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		fn(ctx)
	})
	if !ok {
		app.logger.Warn("background task queue full; task dropped")
	}
}
