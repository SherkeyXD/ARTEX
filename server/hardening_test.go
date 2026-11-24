package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGzipMiddlewareCompressesJSONAndSkipsSSE(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/data", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"hello": strings.Repeat("world-", 50)})
	})
	mux.HandleFunc("GET /api/exploration/activity/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: ping\n\n"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	})
	mux.HandleFunc("OPTIONS /api/data", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	h := gzipMiddleware(cors(mux))

	// 1) JSON with Accept-Encoding: gzip should be compressed.
	req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip Content-Encoding, got %q", rec.Header().Get("Content-Encoding"))
	}
	gr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	plain, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil {
		t.Fatalf("gunzip read: %v", err)
	}
	if !strings.Contains(string(plain), "world-world-") {
		t.Fatalf("unexpected uncompressed payload: %s", plain)
	}

	// 2) SSE endpoint must bypass gzip even when Accept-Encoding: gzip is set.
	sseReq := httptest.NewRequest(http.MethodGet, "/api/exploration/activity/stream", nil)
	sseReq.Header.Set("Accept-Encoding", "gzip")
	sseRec := httptest.NewRecorder()
	h.ServeHTTP(sseRec, sseReq)
	if enc := sseRec.Header().Get("Content-Encoding"); enc != "" {
		t.Fatalf("SSE must not be gzip-encoded, got %q", enc)
	}
	if sseRec.Body.String() != "data: ping\n\n" {
		t.Fatalf("unexpected SSE body: %q", sseRec.Body.String())
	}

	// 3) CORS preflight must advertise PATCH and Authorization and keep 204 uncompressed.
	optReq := httptest.NewRequest(http.MethodOptions, "/api/data", nil)
	optReq.Header.Set("Accept-Encoding", "gzip")
	optRec := httptest.NewRecorder()
	h.ServeHTTP(optRec, optReq)
	if optRec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS status=%d, want 204", optRec.Code)
	}
	if optRec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("204 must not set Content-Encoding, got %q", optRec.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(optRec.Header().Get("Access-Control-Allow-Methods"), "PATCH") {
		t.Fatalf("CORS methods missing PATCH: %q", optRec.Header().Get("Access-Control-Allow-Methods"))
	}
	if !strings.Contains(optRec.Header().Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("CORS headers missing Authorization: %q", optRec.Header().Get("Access-Control-Allow-Headers"))
	}
}

func TestDecodeEnforcesBodySizeLimit(t *testing.T) {
	// Empty body returns io.EOF for optional-body endpoints.
	var v map[string]any
	emptyReq := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(""))
	if err := decode(emptyReq, &v); err != io.EOF {
		t.Fatalf("empty decode err=%v, want io.EOF", err)
	}

	// Oversized JSON body is rejected before decoding the entire stream.
	oversized := `{"data":"` + strings.Repeat("a", maxDefaultJSONBodyBytes+1024) + `"}`
	bigReq := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(oversized))
	if err := decode(bigReq, &v); err == nil {
		t.Fatal("expected error for oversized request body")
	}
}

func TestLoginAttemptLimiter(t *testing.T) {
	var lim loginAttemptLimiter
	now := time.Unix(1_700_000_000, 0)
	ip := "192.0.2.10"

	for i := 0; i < loginRateLimitMaxFailures; i++ {
		if ok, _ := lim.allow(ip, now); !ok {
			t.Fatalf("unexpected block at failure #%d", i)
		}
		lim.recordFailure(ip, now)
	}
	if ok, retry := lim.allow(ip, now.Add(time.Second)); ok || retry <= 0 {
		t.Fatalf("expected IP to be blocked with positive retry duration, got ok=%v retry=%v", ok, retry)
	}

	// Unrelated IP remains unaffected.
	if ok, _ := lim.allow("192.0.2.99", now); !ok {
		t.Fatal("unrelated IP should not be rate limited")
	}

	// Window expiry clears the block.
	if ok, _ := lim.allow(ip, now.Add(loginRateLimitWindow+time.Second)); !ok {
		t.Fatal("expected block to expire after window")
	}

	// Reset clears prior failures.
	lim.recordFailure(ip, now)
	lim.reset(ip)
	if ok, _ := lim.allow(ip, now); !ok {
		t.Fatal("expected reset to clear failure counter")
	}
}
