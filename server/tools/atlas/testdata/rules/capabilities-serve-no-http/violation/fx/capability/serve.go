package capability

import "net/http"

// Endpoint serves HTTP from inside a capability.
type Endpoint struct{}

// ServeHTTP answers a request.
func (Endpoint) ServeHTTP(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

// Mount registers on the process mux without naming it.
func Mount() {
	http.DefaultServeMux.Handle("/x", Endpoint{})
}

// Listen starts its own server.
func Listen(addr string) error {
	server := &http.Server{Addr: addr}
	return server.ListenAndServe()
}
