package httpapi_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestEmbeddedConsoleAndStaticContentTypes(t *testing.T) {
	server := apiServer(t)
	for _, fixture := range []struct {
		path        string
		contentType string
		marker      string
	}{
		{"/", "text/html", "低轨星窗避碰裁决台"},
		{"/app.js", "text/javascript", "/api/v1/events"},
		{"/style.css", "text/css", ".events"},
	} {
		response, err := server.Client().Get(server.URL + fixture.path)
		if err != nil {
			t.Fatal(err)
		}
		payload, readErr := io.ReadAll(response.Body)
		response.Body.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if response.StatusCode != http.StatusOK ||
			!strings.Contains(response.Header.Get("Content-Type"), fixture.contentType) ||
			!strings.Contains(string(payload), fixture.marker) {
			t.Fatalf("%s status=%d type=%s", fixture.path, response.StatusCode, response.Header.Get("Content-Type"))
		}
	}
}

func TestFrontendDependsOnStableLiveFields(t *testing.T) {
	server := apiServer(t)
	status, payload := requestJSON(t, server.Client(), http.MethodGet, server.URL+"/health/ready", nil, nil)
	if status != http.StatusOK || payload["status"] != "ready" ||
		payload["recovery_complete"] != true || payload["algorithm_version"] == "" {
		t.Fatalf("frontend health fixture changed: %#v", payload)
	}
}
