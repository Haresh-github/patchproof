package dashboard

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestServer(t *testing.T, dir string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(NewServer(dir).Handler())
	t.Cleanup(server.Close)
	return server
}

func TestHandleHealth(t *testing.T) {
	server := newTestServer(t, t.TempDir())
	resp, err := http.Get(server.URL + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health = %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("status field = %q, want %q", body["status"], "ok")
	}
}

func TestHandleListRuns(t *testing.T) {
	dir := t.TempDir()
	runID := "11111111111111111111111111111111"
	mustArchive(t, dir, runID, evidenceJSON(runID, "2024-01-01T00:00:00Z", "passed"))

	server := newTestServer(t, dir)
	resp, err := http.Get(server.URL + "/api/runs")
	if err != nil {
		t.Fatalf("GET /api/runs = %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	var body runsResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.TotalCount != 1 || len(body.Runs) != 1 || body.Runs[0].RunID != runID {
		t.Fatalf("body = %+v, want one run %q", body, runID)
	}
}

func TestHandleRunDetail(t *testing.T) {
	dir := t.TempDir()
	runID := "11111111111111111111111111111111"
	mustArchive(t, dir, runID, evidenceJSON(runID, "2024-01-01T00:00:00Z", "passed"))

	server := newTestServer(t, dir)
	resp, err := http.Get(server.URL + "/api/runs/" + runID)
	if err != nil {
		t.Fatalf("GET /api/runs/%s = %v", runID, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	var detail RunDetail
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if detail.Overview.RunID != runID {
		t.Fatalf("Overview.RunID = %q, want %q", detail.Overview.RunID, runID)
	}
}

func TestHandleRunDetailUnknownRunID(t *testing.T) {
	dir := t.TempDir()
	server := newTestServer(t, dir)
	resp, err := http.Get(server.URL + "/api/runs/ffffffffffffffffffffffffffffffff")
	if err != nil {
		t.Fatalf("GET = %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}
}

func TestHandleRunDetailRejectsPathTraversalAttempt(t *testing.T) {
	dir := t.TempDir()
	server := newTestServer(t, dir)
	// Encode a traversal attempt within a single path segment.
	resp, err := http.Get(server.URL + "/api/runs/" + "..%2f..%2f..%2fetc%2fpasswd")
	if err != nil {
		t.Fatalf("GET = %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 400 or 404 (never 200 or 500)", resp.StatusCode)
	}
}

func TestHandleRunDetailRejectsInvalidRunIDFormat(t *testing.T) {
	dir := t.TempDir()
	server := newTestServer(t, dir)
	resp, err := http.Get(server.URL + "/api/runs/not-valid!!")
	if err != nil {
		t.Fatalf("GET = %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
}

func TestSecurityHeadersPresentOnAllResponses(t *testing.T) {
	dir := t.TempDir()
	server := newTestServer(t, dir)

	paths := []string{"/api/health", "/api/runs", "/", "/does-not-exist"}
	for _, path := range paths {
		resp, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatalf("GET %s = %v", path, err)
		}
		resp.Body.Close()
		for _, header := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy", "Cache-Control"} {
			if resp.Header.Get(header) == "" {
				t.Errorf("GET %s missing header %s", path, header)
			}
		}
		csp := resp.Header.Get("Content-Security-Policy")
		if !strings.Contains(csp, "default-src 'none'") {
			t.Errorf("GET %s CSP = %q, want a restrictive default-src", path, csp)
		}
	}
}

func TestHandleListRunsIsDeterministic(t *testing.T) {
	dir := t.TempDir()
	run1 := "11111111111111111111111111111111"
	run2 := "22222222222222222222222222222222"
	mustArchive(t, dir, run1, evidenceJSON(run1, "2024-01-01T00:00:00Z", "passed"))
	mustArchive(t, dir, run2, evidenceJSON(run2, "2024-01-02T00:00:00Z", "passed"))
	server := newTestServer(t, dir)

	get := func() string {
		resp, err := http.Get(server.URL + "/api/runs")
		if err != nil {
			t.Fatalf("GET = %v", err)
		}
		defer resp.Body.Close()
		var body runsResponse
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		ids := make([]string, 0, len(body.Runs))
		for _, run := range body.Runs {
			ids = append(ids, run.RunID)
		}
		return strings.Join(ids, ",")
	}

	first := get()
	second := get()
	if first != second {
		t.Fatalf("non-deterministic order: %q vs %q", first, second)
	}
}

func TestEmbeddedStaticAssetsServed(t *testing.T) {
	dir := t.TempDir()
	server := newTestServer(t, dir)

	for _, path := range []string{"/", "/app.js", "/styles.css"} {
		resp, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatalf("GET %s = %v", path, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want %d", path, resp.StatusCode, http.StatusOK)
		}
	}
}

func TestHandleRunDetailHTMLInjectionIsEscapedNotExecuted(t *testing.T) {
	dir := t.TempDir()
	runID := "11111111111111111111111111111111"
	payload := `{"schema_version":"1.6","run_id":"` + runID + `","created_at":"2024-01-01T00:00:00Z","status":"passed","policy":{"status":"failed","error_count":1,"findings":[{"rule_id":"R1","severity":"error","message":"<script>alert(1)</script>","affected_files":["a.go"]}]}}`
	mustArchive(t, dir, runID, payload)

	server := newTestServer(t, dir)
	resp, err := http.Get(server.URL + "/api/runs/" + runID)
	if err != nil {
		t.Fatalf("GET = %v", err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") == "" || !strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", resp.Header.Get("Content-Type"))
	}
	buf := make([]byte, 8192)
	n, _ := resp.Body.Read(buf)
	body := string(buf[:n])
	if strings.Contains(body, "<script>") {
		t.Fatalf("response contains an unescaped script tag: %s", body)
	}
}

func TestValidateLoopbackAddressAcceptsLoopback(t *testing.T) {
	valid := []string{"127.0.0.1:8080", "localhost:8080", "[::1]:8080", "127.0.0.1:0"}
	for _, addr := range valid {
		if err := ValidateLoopbackAddress(addr); err != nil {
			t.Errorf("ValidateLoopbackAddress(%q) = %v, want nil", addr, err)
		}
	}
}

func TestValidateLoopbackAddressRejectsNonLoopback(t *testing.T) {
	invalid := []string{
		"0.0.0.0:8080",
		":8080",
		"[::]:8080",
		"8.8.8.8:8080",
		"192.168.1.5:8080",
		"example.com:8080",
		"not-an-address",
	}
	for _, addr := range invalid {
		if err := ValidateLoopbackAddress(addr); err == nil {
			t.Errorf("ValidateLoopbackAddress(%q) = nil, want error", addr)
		}
	}
}

func TestHandleListRunsSurfacesWarningCountWithoutLeakingDetails(t *testing.T) {
	dir := t.TempDir()
	goodID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	badID := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	mustArchive(t, dir, goodID, evidenceJSON(goodID, "2024-01-01T00:00:00Z", "passed"))
	mustArchive(t, dir, badID, "not json")

	server := newTestServer(t, dir)
	resp, err := http.Get(server.URL + "/api/runs")
	if err != nil {
		t.Fatalf("GET = %v", err)
	}
	defer resp.Body.Close()
	var body runsResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.WarningCount != 1 {
		t.Fatalf("WarningCount = %d, want 1", body.WarningCount)
	}
	if len(body.Runs) != 1 {
		t.Fatalf("len(Runs) = %d, want 1", len(body.Runs))
	}
}
