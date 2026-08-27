package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
)

func DigestBytes(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func DigestJSON(value any) (string, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return "", WrapError(ErrBadRequest, "cannot canonicalize payload", err)
	}
	return DigestBytes(payload), nil
}

func CanonicalAuthorization(event Event, frozen FreezeRound, candidate ManeuverCandidate, decision Decision, evidenceDigests []string, previousAudit string) (string, string) {
	var builder strings.Builder
	builder.WriteString("authorization-v1\n")
	builder.WriteString("event_id=" + event.ID + "\n")
	builder.WriteString("round_no=" + strconv.Itoa(frozen.RoundNo) + "\n")
	builder.WriteString("frozen_event_version=" + strconv.FormatInt(frozen.FrozenEventVersion, 10) + "\n")
	builder.WriteString("candidate_id=" + candidate.ID + "\n")
	builder.WriteString("execute_at_ns=" + strconv.FormatInt(candidate.ExecuteAtNS, 10) + "\n")
	builder.WriteString("delta_v_um_s=" + strconv.FormatInt(candidate.DeltaVUMS, 10) + "\n")
	builder.WriteString("fuel_cost_mg=" + strconv.FormatInt(candidate.FuelCostMG, 10) + "\n")
	builder.WriteString("post_risk_low_ppb=" + strconv.FormatInt(candidate.PostRiskLowPPB, 10) + "\n")
	builder.WriteString("post_risk_high_ppb=" + strconv.FormatInt(candidate.PostRiskHighPPB, 10) + "\n")
	builder.WriteString("algorithm_version=" + decision.AlgorithmVersion + "\n")
	builder.WriteString("decided_at_ns=" + strconv.FormatInt(decision.DecidedAtNS, 10) + "\n")
	builder.WriteString("previous_audit_digest=" + previousAudit + "\n")
	for index, digest := range evidenceDigests {
		builder.WriteString("evidence_" + strconv.Itoa(index) + "=" + digest + "\n")
	}
	payload := builder.String()
	return payload, DigestBytes([]byte(payload))
}
