package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthMiddleware(t *testing.T) {
	// Ensure cfgManager is initialized (it is via init(), but let's be safe)
	if cfgManager == nil {
		cfgManager = NewConfigManager()
	}

	// Set a known API key for testing
	cfgManager.SetAPIKey("test_secret_key")

	// Setup a dummy handler that the middleware will wrap
	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Authorized"))
	})

	// Case 1: No API Key provided (should be Unauthorized)
	req1 := httptest.NewRequest("GET", "/", nil)
	rr1 := httptest.NewRecorder()
	authMiddleware(dummyHandler).ServeHTTP(rr1, req1)

	if status := rr1.Code; status != http.StatusUnauthorized {
		t.Errorf("Handler returned wrong status code: got %v want %v",
			status, http.StatusUnauthorized)
	}

	// Case 2: Incorrect API Key (should be Unauthorized)
	req2 := httptest.NewRequest("GET", "/", nil)
	req2.Header.Set("X-API-Key", "incorrect_key")
	rr2 := httptest.NewRecorder()

	// Temporarily set a dummy config API key for testing
	originalAPIKey := cfgManager.GetAPIKey()
	cfgManager.SetAPIKey("correct_key")
	defer cfgManager.SetAPIKey(originalAPIKey) // Restore original after test

	authMiddleware(dummyHandler).ServeHTTP(rr2, req2)

	if status := rr2.Code; status != http.StatusUnauthorized {
		t.Errorf("Handler returned wrong status code: got %v want %v",
			status, http.StatusUnauthorized)
	}

	// Case 3: Correct API Key in header (should be Authorized)
	req3 := httptest.NewRequest("GET", "/", nil)
	req3.Header.Set("X-API-Key", "correct_key")
	rr3 := httptest.NewRecorder()
	authMiddleware(dummyHandler).ServeHTTP(rr3, req3)

	if status := rr3.Code; status != http.StatusOK {
		t.Errorf("Handler returned wrong status code: got %v want %v",
			status, http.StatusOK)
	}

	// Case 4: Correct API Key in query parameter (should be Authorized)
	req4 := httptest.NewRequest("GET", "/?api_key=correct_key", nil)
	rr4 := httptest.NewRecorder()
	authMiddleware(dummyHandler).ServeHTTP(rr4, req4)

	if status := rr4.Code; status != http.StatusOK {
		t.Errorf("Handler returned wrong status code: got %v want %v",
			status, http.StatusOK)
	}
}

func TestSecurityHeadersMiddleware(t *testing.T) {
	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest("GET", "/", nil)
	rr := httptest.NewRecorder()

	securityHeadersMiddleware(dummyHandler).ServeHTTP(rr, req)

	expectedHeaders := map[string]string{
		"X-Frame-Options":           "DENY",
		"X-Content-Type-Options":    "nosniff",
		"X-XSS-Protection":          "1; mode=block",
		"Strict-Transport-Security": "max-age=63072000; includeSubDomains",
	}

	for key, val := range expectedHeaders {
		if got := rr.Header().Get(key); got != val {
			t.Errorf("Header %s: got %s, want %s", key, got, val)
		}
	}
}
