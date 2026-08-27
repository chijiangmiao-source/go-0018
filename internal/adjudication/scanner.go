package adjudication

import (
	"context"
	"time"
)

func (e *Engine) ScanDue(ctx context.Context) map[string]error {
	failures := make(map[string]error)
	events, err := e.store.DueCollecting(ctx, e.clock.Now().UnixNano(), 100)
	if err != nil {
		failures["*"] = err
		return failures
	}
	for _, event := range events {
		if _, err := e.Adjudicate(ctx, event.ID); err != nil {
			failures[event.ID] = err
		}
	}
	return failures
}

func (e *Engine) RunScanner(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Second
	}
	e.ScanDue(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			e.ScanDue(ctx)
		}
	}
}
