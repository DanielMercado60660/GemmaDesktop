package app

import "context"

// LiveEvent notifies connected UI transports of state changes and streamed token deltas.
type LiveEvent struct {
	Type  string `json:"type"`
	RunID string `json:"runId,omitempty"`
}

func (c *Core) Context() context.Context {
	if c == nil || c.ctx == nil {
		return context.Background()
	}
	return c.ctx
}

// SubscribeLiveEvents registers a non-blocking subscriber for push notifications.
func (c *Core) SubscribeLiveEvents() (<-chan LiveEvent, func()) {
	ch := make(chan LiveEvent, 128)
	c.liveMu.Lock()
	if c.liveSubs == nil {
		c.liveSubs = map[chan LiveEvent]struct{}{}
	}
	c.liveSubs[ch] = struct{}{}
	c.liveMu.Unlock()
	return ch, func() {
		c.liveMu.Lock()
		delete(c.liveSubs, ch)
		c.liveMu.Unlock()
	}
}

func (c *Core) publishLiveEvent(ev LiveEvent) {
	if c == nil {
		return
	}
	c.liveMu.Lock()
	for ch := range c.liveSubs {
		select {
		case ch <- ev:
		default:
		}
	}
	c.liveMu.Unlock()
}
