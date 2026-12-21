package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunProbe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	if err := runProbe(server.URL + "/readyz"); err != nil {
		t.Fatalf("healthy probe failed: %v", err)
	}
	if err := runProbe(server.URL + "/fail"); err == nil {
		t.Fatal("503 probe succeeded")
	}
	for _, target := range []string{"", "ftp://example.test/health", "http://user@example.test/health", "://bad"} {
		if err := runProbe(target); err == nil {
			t.Fatalf("invalid target %q succeeded", target)
		}
	}
}
