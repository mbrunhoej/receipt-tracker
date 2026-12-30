package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
)

// StripRootPath accepts requests both with and without the root path. The proxies remove it.
func StripRootPath(rootPath string, next http.Handler) http.Handler {
	prefix := strings.TrimSuffix(rootPath, "/")
	stripped := http.StripPrefix(prefix, next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if prefix != "" && strings.HasPrefix(r.URL.Path, prefix+"/") {
			stripped.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// WithTimeout limits how long a request can take. The timeout must stay below the server's
// WriteTimeout, or the client gets no response.
func WithTimeout(timeout time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// CORSPolicy says which other origins may call a service from a browser, with credentials.
type CORSPolicy struct {
	// Origins are matched exactly.
	Origins []string
	// Methods is the comma-separated list a preflight is answered with.
	Methods string
}

// CORS answers preflight requests itself and passes every other request on.
func CORS(policy CORSPolicy, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		allowed := origin != "" && slices.Contains(policy.Origins, origin)
		if allowed {
			header.Set("Access-Control-Allow-Origin", origin)
			header.Set("Access-Control-Allow-Credentials", "true")
		}

		preflight := r.Method == http.MethodOptions &&
			origin != "" &&
			r.Header.Get("Access-Control-Request-Method") != ""
		if !preflight {
			next.ServeHTTP(w, r)
			return
		}
		if !allowed {
			http.Error(w, "Disallowed CORS origin", http.StatusBadRequest)
			return
		}
		header.Add("Vary", "Access-Control-Request-Headers")
		header.Set("Access-Control-Allow-Methods", policy.Methods)
		header.Set("Access-Control-Max-Age", "600")
		if requested := r.Header.Get("Access-Control-Request-Headers"); requested != "" {
			header.Set("Access-Control-Allow-Headers", requested)
		}
		w.WriteHeader(http.StatusOK)
	})
}
