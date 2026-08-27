package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"leo-conjunction-uplink-arbiter/internal/adjudication"
	"leo-conjunction-uplink-arbiter/internal/domain"
	"leo-conjunction-uplink-arbiter/internal/httpapi"
	"leo-conjunction-uplink-arbiter/internal/store"
)

const apiEpoch int64 = 1_850_000_000_000_000_000

func apiServer(t *testing.T) *httptest.Server {
	t.Helper()
	storage, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storage.Close() })
	engine := adjudication.New(storage, domain.NewFixedClock(time.Unix(0, apiEpoch)))
	if _, err := engine.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(engine).Handler())
	t.Cleanup(server.Close)
	return server
}

func requestJSON(t *testing.T, client *http.Client, method, url string, body any, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(payload)
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var value map[string]any
	if err := json.NewDecoder(response.Body).Decode(&value); err != nil {
		t.Fatalf("decode %s %s: %v", method, url, err)
	}
	return response.StatusCode, value
}

func evidenceHeaders(version string, key string) map[string]string {
	return map[string]string{"If-Match-Version": version, "Idempotency-Key": key}
}

func TestHTTPCompleteAuthorizationFlow(t *testing.T) {
	server := apiServer(t)
	client := server.Client()
	base := server.URL + "/api/v1/events/API-FLOW"
	status, created := requestJSON(t, client, http.MethodPost, server.URL+"/api/v1/events", map[string]any{
		"event_id":                    "API-FLOW",
		"primary_satellite_id":        "SAT-A",
		"secondary_satellite_id":      "SAT-B",
		"collect_from_ns":             apiEpoch - 1000,
		"decision_deadline_ns":        apiEpoch,
		"uplink_end_ns":               apiEpoch + 10000,
		"forecast_max_age_ns":         2000,
		"authorization_threshold_ppb": 50,
		"max_reevaluations":           2,
	}, nil)
	if status != http.StatusCreated || created["state"] != "COLLECTING" {
		t.Fatalf("create status=%d payload=%#v", status, created)
	}
	status, _ = requestJSON(t, client, http.MethodPost, base+"/forecasts", map[string]any{
		"forecast_id": "F", "source_id": "RADAR", "source_sequence": 1,
		"epoch_ns": apiEpoch, "valid_until_ns": apiEpoch + 1000,
		"pre_maneuver_low_ppb": 100, "pre_maneuver_high_ppb": 500,
	}, evidenceHeaders("1", "api-f"))
	if status != http.StatusCreated {
		t.Fatalf("forecast status %d", status)
	}
	for index, satellite := range []string{"SAT-A", "SAT-B"} {
		status, _ = requestJSON(t, client, http.MethodPost, base+"/health-snapshots", map[string]any{
			"snapshot_id": "H-" + satellite, "satellite_id": satellite,
			"source_id": "HEALTH", "source_sequence": 1, "observed_at_ns": apiEpoch,
			"thruster_enabled": true, "attitude_mode": "BURN",
			"fuel_mg": 100, "max_impulse_um_s": 100,
		}, evidenceHeaders([]string{"2", "3"}[index], "api-h-"+satellite))
		if status != http.StatusCreated {
			t.Fatalf("health %s status %d", satellite, status)
		}
	}
	status, _ = requestJSON(t, client, http.MethodPost, base+"/candidates", map[string]any{
		"candidate_id": "C", "forecast_id": "F", "satellite_id": "SAT-A",
		"source_id": "PLANNER", "source_sequence": 1, "execute_at_ns": apiEpoch + 100,
		"delta_v_um_s": 10, "fuel_cost_mg": 10, "required_attitude": "BURN",
		"post_risk_low_ppb": 10, "post_risk_high_ppb": 40,
		"constraints": map[string]any{"min_preparation_ns": 50, "blackout_windows": []any{}},
	}, evidenceHeaders("4", "api-c"))
	if status != http.StatusCreated {
		t.Fatalf("candidate status %d", status)
	}
	if status, _ = requestJSON(t, client, http.MethodPost, base+"/freeze", nil, nil); status != http.StatusOK {
		t.Fatalf("freeze status %d", status)
	}
	status, adjudicated := requestJSON(t, client, http.MethodPost, base+"/adjudicate", nil, nil)
	if status != http.StatusOK || adjudicated["state"] != "AUTHORIZED" {
		t.Fatalf("adjudicate status=%d payload=%#v", status, adjudicated)
	}
	status, authorization := requestJSON(t, client, http.MethodGet, base+"/authorization", nil, nil)
	if status != http.StatusOK || authorization["package_digest"] == "" {
		t.Fatalf("authorization status=%d payload=%#v", status, authorization)
	}
}

func TestHTTPRequiresOptimisticEvidenceHeaders(t *testing.T) {
	server := apiServer(t)
	status, payload := requestJSON(t, server.Client(), http.MethodPost,
		server.URL+"/api/v1/events/unknown/forecasts", map[string]any{}, nil)
	if status != http.StatusBadRequest || payload["code"] != "ERR_BAD_REQUEST" {
		t.Fatalf("status=%d payload=%#v", status, payload)
	}
}
