package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDevproxyRoutesAPIAndKeepsHost(t *testing.T) {
	backend := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, name+" "+r.Host+" "+r.URL.Path)
		}))
	}
	api, client := backend("api"), backend("client")
	defer api.Close()
	defer client.Close()
	handler, err := newHandler(api.URL, client.URL)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/api/v1/health/ready": "api localhost:6657 /api/v1/health/ready",
		"/api":                 "api localhost:6657 /api",
		"/apiary":              "client localhost:6657 /apiary",
		"/assets/1":            "client localhost:6657 /assets/1",
	} {
		request := httptest.NewRequest(http.MethodGet, "http://localhost:6657"+path, nil)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if got := recorder.Body.String(); got != want {
			t.Errorf("%s: got %q, want %q", path, got, want)
		}
		isolated := recorder.Header().Get("Cross-Origin-Opener-Policy") == "same-origin"
		if fromClient := want[:6] == "client"; isolated != fromClient {
			t.Errorf("%s: cross-origin isolation headers = %v, want %v", path, isolated, fromClient)
		}
	}
}

func TestParseOriginRefusesPaths(t *testing.T) {
	for _, raw := range []string{"127.0.0.1:6680", "http://127.0.0.1:6680/api", "ftp://x"} {
		if _, err := parseOrigin(raw); err == nil {
			t.Errorf("%q was accepted", raw)
		}
	}
}
