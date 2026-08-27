package adjudication

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"leo-conjunction-uplink-arbiter/internal/domain"
	"leo-conjunction-uplink-arbiter/internal/store"
	"leo-conjunction-uplink-arbiter/internal/validation"
)

const AlgorithmVersion = "integer-lexicographic-v1"

type Engine struct {
	store     *store.Store
	clock     domain.Clock
	locks     sync.Map
	recovered atomic.Bool
}

func New(storage *store.Store, clock domain.Clock) *Engine {
	if clock == nil {
		clock = domain.RealClock{}
	}
	return &Engine{store: storage, clock: clock}
}

func (e *Engine) Store() *store.Store {
	return e.store
}

func (e *Engine) NowNS() int64 {
	return e.clock.Now().UnixNano()
}

func (e *Engine) eventLock(eventID string) *sync.Mutex {
	value, _ := e.locks.LoadOrStore(eventID, &sync.Mutex{})
	return value.(*sync.Mutex)
}

func (e *Engine) Freeze(ctx context.Context, eventID string) (domain.FreezeRound, error) {
	lock := e.eventLock(eventID)
	lock.Lock()
	defer lock.Unlock()
	return e.store.Freeze(ctx, eventID, e.clock.Now().UnixNano())
}

func (e *Engine) Adjudicate(ctx context.Context, eventID string) (domain.Decision, error) {
	lock := e.eventLock(eventID)
	lock.Lock()
	defer lock.Unlock()
	return e.adjudicateLocked(ctx, eventID)
}

func (e *Engine) adjudicateLocked(ctx context.Context, eventID string) (domain.Decision, error) {
	event, err := e.store.Event(ctx, eventID)
	if err != nil {
		return domain.Decision{}, err
	}
	if event.State == domain.StateAuthorized || event.State == domain.StateHold || event.State == domain.StateTerminated {
		decision, err := e.store.Decision(ctx, event.ID, event.RoundNo)
		if err != nil {
			return domain.Decision{}, err
		}
		if event.State == domain.StateAuthorized {
			if _, err := e.store.Authorization(ctx, event.ID); err != nil {
				return domain.Decision{}, err
			}
		}
		return decision, nil
	}
	var frozen domain.FreezeRound
	if event.State == domain.StateCollecting {
		frozen, err = e.store.Freeze(ctx, event.ID, e.clock.Now().UnixNano())
		if err != nil {
			return domain.Decision{}, err
		}
		event, err = e.store.Event(ctx, event.ID)
		if err != nil {
			return domain.Decision{}, err
		}
	} else if event.State == domain.StatePendingDecision {
		frozen, err = e.store.FreezeRound(ctx, event.ID, event.RoundNo)
		if err != nil {
			return domain.Decision{}, err
		}
	} else {
		return domain.Decision{}, domain.NewError(domain.ErrIllegalTransition, "event cannot be adjudicated")
	}
	material, err := e.store.LoadFrozenMaterial(ctx, event.ID, event.RoundNo)
	if err != nil {
		return domain.Decision{}, err
	}
	nowNS := e.clock.Now().UnixNano()
	assessment := validation.Evaluate(validation.Snapshot{
		Event:      event,
		Frozen:     material.Round,
		Forecasts:  material.Forecasts,
		Health:     material.Health,
		Candidates: material.Candidates,
	}, nowNS)
	ranked, err := RankFeasible(assessment.Candidates)
	if err != nil {
		return domain.Decision{}, err
	}
	decision := domain.Decision{
		EventID:          event.ID,
		RoundNo:          event.RoundNo,
		AlgorithmVersion: AlgorithmVersion,
		DecidedAtNS:      nowNS,
		ReasonCodes:      append([]domain.ReasonCode(nil), assessment.GlobalReasons...),
	}
	if assessment.Unrecoverable {
		decision.Outcome = domain.OutcomeTerminated
	} else if len(ranked) == 0 {
		decision.Outcome = domain.OutcomeHold
		for _, candidate := range assessment.Candidates {
			decision.ReasonCodes = append(decision.ReasonCodes, candidate.Reasons...)
		}
	} else if ranked[0].Candidate.PostRiskHighPPB > event.AuthorizationThreshold {
		decision.Outcome = domain.OutcomeHold
		decision.ReasonCodes = append(decision.ReasonCodes, domain.ReasonRiskAboveThreshold)
	} else {
		decision.Outcome = domain.OutcomeAuthorized
		decision.SelectedCandidateID = ranked[0].Candidate.ID
		decision.ReasonCodes = []domain.ReasonCode{}
	}
	if decision.Outcome == domain.OutcomeHold && event.ReevaluationCount >= event.MaxReevaluations {
		decision.Outcome = domain.OutcomeTerminated
		decision.ReasonCodes = append(decision.ReasonCodes, domain.ReasonReevaluationsExhausted)
	}
	decision.ReasonCodes = validation.SortReasons(decision.ReasonCodes)
	digestInput := decision
	digestInput.ResultDigest = ""
	decision.ResultDigest, err = domain.DigestJSON(digestInput)
	if err != nil {
		return domain.Decision{}, err
	}
	var authorization *domain.AuthorizationPackage
	if decision.Outcome == domain.OutcomeAuthorized {
		selected := ranked[0].Candidate
		previous, err := e.store.LatestAuditDigest(ctx, event.ID)
		if err != nil {
			return domain.Decision{}, err
		}
		digests := make([]string, len(frozen.Evidence))
		for index, item := range frozen.Evidence {
			digests[index] = item.ContentDigest
		}
		payload, digest := domain.CanonicalAuthorization(
			event, frozen, selected, decision, digests, previous,
		)
		authorization = &domain.AuthorizationPackage{
			PackageID:           "auth-" + digest[:20],
			EventID:             event.ID,
			RoundNo:             event.RoundNo,
			CanonicalPayload:    payload,
			PackageDigest:       digest,
			PreviousAuditDigest: previous,
			CreatedAtNS:         nowNS,
		}
	}
	var nextEvaluation *int64
	if decision.Outcome == domain.OutcomeHold {
		next := nowNS + int64(30*time.Second)
		if next > event.UplinkEndNS {
			next = event.UplinkEndNS
		}
		nextEvaluation = &next
	}
	return e.store.CommitDecision(ctx, frozen, decision, authorization, nextEvaluation)
}

func (e *Engine) Reopen(ctx context.Context, eventID string, expectedVersion, newDeadlineNS int64) (domain.Event, error) {
	lock := e.eventLock(eventID)
	lock.Lock()
	defer lock.Unlock()
	return e.store.Reopen(ctx, eventID, expectedVersion, newDeadlineNS, e.clock.Now().UnixNano())
}

func (e *Engine) Ready(ctx context.Context) error {
	if !e.recovered.Load() {
		return domain.NewError(domain.ErrRecoveryFailed, "startup recovery has not completed")
	}
	return e.store.Ready(ctx)
}

func (e *Engine) String() string {
	return fmt.Sprintf("arbiter[%s]", AlgorithmVersion)
}
