package dashboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"patchproof/internal/history"
	staticassets "patchproof/web/dashboard"
)

// Server serves the PatchProof local verification-history dashboard: a
// small set of read-only JSON API endpoints plus the embedded static
// HTML/CSS/JS UI. Server never accepts a client-supplied file system path;
// every run it serves is located only by a validated run ID discovered
// inside historyDir (see internal/history).
type Server struct {
	historyDir string
}

// NewServer returns a Server that serves runs archived under historyDir.
func NewServer(historyDir string) *Server {
	return &Server{historyDir: historyDir}
}

// Handler returns the complete HTTP handler for the dashboard, including
// security headers applied to every response.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/runs", s.handleListRuns)
	mux.HandleFunc("GET /api/runs/{run_id}", s.handleRunDetail)
	mux.HandleFunc("GET /", s.handleStatic)
	return securityHeaders(mux)
}

// staticFiles maps the small, fixed set of URL paths this dashboard serves
// to their embedded asset file names. Unlike http.FileServer, this
// hand-rolled mapping never performs directory listing, range requests, or
// path-based file system lookups, and it keeps full control over response
// headers (including Cache-Control) for every response, including 404s.
var staticFiles = map[string]string{
	"/":           "index.html",
	"/index.html": "index.html",
	"/app.js":     "app.js",
	"/styles.css": "styles.css",
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	name, ok := staticFiles[r.URL.Path]
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	data, err := staticassets.FS.ReadFile(name)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to load static asset")
		return
	}
	w.Header().Set("Content-Type", staticContentType(name))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func staticContentType(name string) string {
	switch {
	case strings.HasSuffix(name, ".html"):
		return "text/html; charset=utf-8"
	case strings.HasSuffix(name, ".js"):
		return "text/javascript; charset=utf-8"
	case strings.HasSuffix(name, ".css"):
		return "text/css; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

// securityHeaders wraps next with the response headers required for this
// milestone: a strict Content-Security-Policy that prevents loading any
// remote script, frame, font, or style; a MIME-sniffing opt-out; a strict
// referrer policy; and a cache-control directive that keeps sensitive
// summarized evidence data out of shared or persistent caches.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

type runsResponse struct {
	Runs         []RunSummary `json:"runs"`
	TotalCount   int          `json:"total_count"`
	WarningCount int          `json:"warning_count"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	summaries, warningCount, err := LoadRuns(s.historyDir)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to load run history")
		return
	}
	writeJSON(w, http.StatusOK, runsResponse{
		Runs:         summaries,
		TotalCount:   len(summaries),
		WarningCount: warningCount,
	})
}

func (s *Server) handleRunDetail(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("run_id")
	if err := history.ValidateRunID(runID); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid run ID")
		return
	}
	detail, err := LoadRunDetail(s.historyDir, runID)
	if err != nil {
		if errors.Is(err, history.ErrRunNotFound) {
			writeJSONError(w, http.StatusNotFound, "run not found")
			return
		}
		writeJSONError(w, http.StatusNotFound, "run not found or could not be read")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// ValidateLoopbackAddress reports whether addr (a "host:port" listen
// address) refers only to a loopback interface. It rejects addresses that
// would bind to all interfaces (such as "0.0.0.0", "::", or a bare port
// like ":8080"), public IP addresses, and arbitrary non-loopback network
// interfaces. "localhost" and any IP for which net.IP.IsLoopback reports
// true (127.0.0.0/8, ::1) are accepted.
func ValidateLoopbackAddress(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("dashboard: invalid --listen address %q: %w", addr, err)
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return fmt.Errorf("dashboard: --listen address %q would bind to all interfaces; only loopback addresses are allowed", addr)
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("dashboard: --listen host %q is not a valid loopback address", host)
	}
	if !ip.IsLoopback() {
		return fmt.Errorf("dashboard: --listen host %q is not a loopback address; the dashboard must not be exposed remotely", host)
	}
	return nil
}
