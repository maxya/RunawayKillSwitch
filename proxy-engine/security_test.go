package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocalAdminHostPolicy(t *testing.T) {
	handler := localAdminOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, tc := range []struct {
		host string
		want int
	}{
		{"localhost:8531", http.StatusNoContent},
		{"127.0.0.1:8531", http.StatusNoContent},
		{"[::1]:8531", http.StatusNoContent},
		{"example.invalid:8531", http.StatusForbidden},
		{"192.0.2.8:8531", http.StatusForbidden},
	} {
		t.Run(tc.host, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Host = tc.host
			out := httptest.NewRecorder()
			handler.ServeHTTP(out, req)
			if out.Code != tc.want {
				t.Fatalf("status = %d, want %d", out.Code, tc.want)
			}
			if out.Code == http.StatusNoContent && out.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("local dashboard response should not be cached")
			}
		})
	}
}

func TestAdminResetOriginPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, origin, site string
		want               bool
	}{
		{"local CLI", "", "", true},
		{"same-origin dashboard", "http://localhost:8531", "same-origin", true},
		{"different origin", "https://example.invalid", "cross-site", false},
		{"same site different port", "http://localhost:8000", "same-site", false},
		{"opaque origin", "null", "", false},
		{"different scheme", "https://localhost:8531", "", false},
		{"non-origin URL", "http://localhost:8531/path", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://localhost:8531/api/reset", nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.site != "" {
				req.Header.Set("Sec-Fetch-Site", tc.site)
			}
			if got := sameOriginAdminRequest(req); got != tc.want {
				t.Fatalf("accepted = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestPreflightFailurePolicy(t *testing.T) {
	for _, tc := range []struct {
		name, reason   string
		strict, locked bool
		err            error
		forward        bool
		status         int
	}{
		{"healthy", "", true, false, nil, true, http.StatusOK},
		{"strict unavailable", "", true, false, errors.New("state unavailable"), false, http.StatusServiceUnavailable},
		{"compatible unavailable", "", false, false, errors.New("state unavailable"), true, http.StatusOK},
		{"known trip always blocks", "Tripped", false, true, errors.New("lock persistence unavailable"), false, http.StatusPaymentRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &ProxyServer{failClosed: tc.strict}
			out := httptest.NewRecorder()
			allowed := s.allowForward(out, tc.locked, tc.reason, tc.err)
			if allowed != tc.forward || out.Code != tc.status {
				t.Fatalf("forward = %t, status = %d; want %t, %d", allowed, out.Code, tc.forward, tc.status)
			}
		})
	}
}

func TestProxyAndWebhookDoNotFollowRedirects(t *testing.T) {
	// Assert the two clients use the refusal policy without network traffic.
	for _, client := range []*http.Client{httpClient, webhookClient} {
		if client.CheckRedirect == nil || !errors.Is(client.CheckRedirect(nil, nil), http.ErrUseLastResponse) {
			t.Fatal("redirects must not be followed")
		}
	}
}
