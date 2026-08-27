package adjudication

import (
	"context"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

type RecoveryReport struct {
	Recovered []string
	Isolated  map[string]string
}

func (e *Engine) Recover(ctx context.Context) (RecoveryReport, error) {
	report := RecoveryReport{Isolated: make(map[string]string)}
	if err := e.store.Ready(ctx); err != nil {
		return report, err
	}
	pending, err := e.store.PendingEvents(ctx)
	if err != nil {
		return report, err
	}
	for _, event := range pending {
		if _, err := e.Adjudicate(ctx, event.ID); err != nil {
			report.Isolated[event.ID] = err.Error()
			_ = e.store.IsolateRecoveryFailure(ctx, event, err, e.clock.Now().UnixNano())
			continue
		}
		report.Recovered = append(report.Recovered, event.ID)
	}
	authorized, err := e.store.ListEvents(ctx, domain.StateAuthorized, 200, 0)
	if err != nil {
		return report, err
	}
	for _, event := range authorized {
		if _, err := e.store.Authorization(ctx, event.ID); err != nil {
			report.Isolated[event.ID] = err.Error()
			_ = e.store.IsolateRecoveryFailure(ctx, event, err, e.clock.Now().UnixNano())
		}
	}
	e.recovered.Store(true)
	return report, nil
}
