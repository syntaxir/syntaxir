package main

import (
	"context"
	"time"
)

// yieldContext is the context of a parse that cancel can stop. The engine checks a context from
// time to time while it parses; on the first check after each interval, Err calls yield, which
// lets the caller of the parse run and cancel it.
type yieldContext struct {
	context.Context
	yield    func()
	interval time.Duration
	next     time.Time
}

// yieldInterval is how long a parse runs before it returns control to JavaScript.
const yieldInterval = 50 * time.Millisecond

func newYieldContext(ctx context.Context, yield func()) *yieldContext {
	return &yieldContext{Context: ctx, yield: yield, interval: yieldInterval, next: time.Now().Add(yieldInterval)}
}

func (c *yieldContext) Err() error {
	if !time.Now().Before(c.next) {
		c.yield()
		c.next = time.Now().Add(c.interval)
	}
	return c.Context.Err()
}
