// Command devproxy puts the client's nsh development server and the
// development server's API on one origin, the way the server serves its
// embedded client in production: the web client calls the API on the origin
// its page came from.
//
// Requests under /api go to the API; everything else, the nsh dev server's
// hot-update WebSocket included, goes to the client. The Host header passes
// through unchanged, because the server checks a session request's Origin
// against the origin it derives from Host. Client responses carry the
// cross-origin isolation headers the server sets on its embedded client.
//
//	go run ./devproxy -listen 127.0.0.1:6657 -api http://127.0.0.1:6680 -client http://127.0.0.1:8790
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:6657", "address the proxy listens on")
	api := flag.String("api", "http://127.0.0.1:6680", "the development server's origin")
	client := flag.String("client", "http://127.0.0.1:8790", "the nsh development server's origin")
	flag.Parse()

	handler, err := newHandler(*api, *client)
	if err != nil {
		fmt.Fprintln(os.Stderr, "devproxy:", err)
		os.Exit(2)
	}
	log.Printf("devproxy: open http://%s (/api -> %s, the rest -> %s)", *listen, *api, *client)
	server := &http.Server{Addr: *listen, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func newHandler(api, client string) (http.Handler, error) {
	apiURL, err := parseOrigin(api)
	if err != nil {
		return nil, fmt.Errorf("-api: %w", err)
	}
	clientURL, err := parseOrigin(client)
	if err != nil {
		return nil, fmt.Errorf("-client: %w", err)
	}
	apiProxy := proxyTo(apiURL)
	clientProxy := proxyTo(clientURL)
	clientProxy.ModifyResponse = func(response *http.Response) error {
		response.Header.Set("Cross-Origin-Opener-Policy", "same-origin")
		response.Header.Set("Cross-Origin-Embedder-Policy", "credentialless")
		return nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			apiProxy.ServeHTTP(w, r)
			return
		}
		clientProxy.ServeHTTP(w, r)
	}), nil
}

// proxyTo forwards to target and keeps the incoming Host header.
func proxyTo(target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			r.SetXForwarded()
		},
		// Server-sent events and the dev server's updates stream.
		FlushInterval: -1,
	}
}

func parseOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("%q is not an origin like http://127.0.0.1:6680", raw)
	}
	u.Path = ""
	return u, nil
}
