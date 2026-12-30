package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"common/httpapi"
	"common/metrics"
)

type api struct {
	config  configuration
	proxy   *httputil.ReverseProxy
	handler http.Handler
}

func newAPI(config configuration) http.Handler {
	showUpstreams(config.services)
	a := &api{config: config, proxy: newProxy()}
	a.handler = metrics.Instrument(http.HandlerFunc(a.route))
	return a
}

func (a *api) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.handler.ServeHTTP(w, r)
}

// route does not use http.ServeMux, which redirects paths such as /a//b instead of
// letting the service that owns them decide. It sets
// r.Pattern itself, for the metrics.
func (a *api) route(w http.ResponseWriter, r *http.Request) {
	// The escaped form keeps %2F and %3F in a path from turning into separators.
	path := r.URL.EscapedPath()
	rootPath := strings.TrimSuffix(a.config.rootPath, "/")
	if rest, ok := strings.CutPrefix(path, rootPath+"/"); ok {
		path = "/" + rest
	}
	if path == "/" {
		r.Pattern = "/{$}"
		a.root(w, r)
		return
	}

	service, rest, ok := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if !ok {
		rejected.WithLabelValues("no_service").Inc()
		writeError(w, http.StatusNotFound, "Not Found")
		return
	}
	address, ok := a.config.services[service]
	if !ok {
		rejected.WithLabelValues("unknown_service").Inc()
		writeError(w, http.StatusNotFound, "Service not found")
		return
	}
	r.Pattern = "/" + service + "/"
	target, err := newTarget(address, "/"+rest, r.URL.RawQuery)
	if err != nil {
		rejected.WithLabelValues("invalid_path").Inc()
		writeError(w, http.StatusBadRequest, "Invalid path")
		return
	}
	a.forward(w, r, &forwarding{service: service, target: target, start: time.Now()})
}

func (a *api) root(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, struct {
		Version  string `json:"version"`
		RootPath string `json:"root_path"`
	}{a.config.version, a.config.rootPath})
}

// forwarding says where a request goes. It travels in the request's context.
type forwarding struct {
	service string
	target  *url.URL
	start   time.Time
}

type forwardingKey struct{}

func (a *api) forward(w http.ResponseWriter, r *http.Request, to *forwarding) {
	inFlight := upstreamInFlight.WithLabelValues(to.service)
	inFlight.Inc()
	finished := false
	// The proxy panics when a response breaks off, to make the server close the connection.
	defer func() {
		inFlight.Dec()
		if !finished {
			upstreamAborted.WithLabelValues(to.service).Inc()
		}
	}()
	a.proxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), forwardingKey{}, to)))
	finished = true
}

func newTarget(address, escapedPath, rawQuery string) (*url.URL, error) {
	path, err := url.PathUnescape(escapedPath)
	if err != nil {
		return nil, err
	}
	return &url.URL{
		Scheme:   "http",
		Host:     address,
		Path:     path,
		RawPath:  escapedPath,
		RawQuery: rawQuery,
	}, nil
}

// newProxy forwards requests and responses as they are, apart from hop-by-hop headers.
// Headers, query strings and bodies carry tokens and password hashes, so never log them.
func newProxy() *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL = r.In.Context().Value(forwardingKey{}).(*forwarding).target
			// ReverseProxy drops these headers unless they are copied.
			for _, name := range []string{
				"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto",
			} {
				if values, ok := r.In.Header[name]; ok {
					r.Out.Header[name] = values
				}
			}
		},
		// Proxy is left unset, so HTTP_PROXY does not divert calls between services.
		Transport: &http.Transport{
			DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			// Counted from when the whole request has been sent, so it does not limit uploads.
			ResponseHeaderTimeout: 30 * time.Second,
			// Uvicorn closes idle connections after 5 seconds. Dropping them earlier avoids
			// sending a request on a connection that is just being closed.
			IdleConnTimeout: 2 * time.Second,
			// Otherwise the transport asks for gzip and unpacks it behind the client's back.
			DisableCompression: true,
		},
		ModifyResponse: func(response *http.Response) error {
			countResponse(response)
			slog.Info("Forwarded", "method", response.Request.Method,
				"address", response.Request.URL.Host, "path", response.Request.URL.Path,
				"status", response.StatusCode)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			countError(r, err)
			slog.Error("Forwarding failed", "method", r.Method,
				"address", r.URL.Host, "path", r.URL.Path, "error", err)
			if isTimeout(err) {
				writeError(w, http.StatusGatewayTimeout, "Service did not respond in time")
				return
			}
			writeError(w, http.StatusBadGateway, "Service is unavailable")
		},
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	httpapi.WriteJSON(w, status, map[string]string{"detail": message})
}
