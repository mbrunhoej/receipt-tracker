package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const connection = "10.0.0.9"

func clientIP(proxies int, remoteAddr string, forwardedFor ...string) string {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = remoteAddr
	for _, value := range forwardedFor {
		request.Header.Add("X-Forwarded-For", value)
	}
	return ClientIP(request, proxies)
}

func TestClientIP(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		proxies      int
		forwardedFor []string
		want         string
	}{
		// TC1
		{"forged entry on the left", 1, []string{"6.6.6.6, 203.0.113.5"}, "203.0.113.5"},
		{"only entry", 1, []string{"203.0.113.5"}, "203.0.113.5"},
		{"entry with a port", 1, []string{"203.0.113.5:4711"}, "203.0.113.5"},
		// TC2
		{"two proxies, two headers", 2, []string{"6.6.6.6, 203.0.113.5", "10.0.0.1"}, "203.0.113.5"},
		// TC3
		{"no proxies", 0, []string{"6.6.6.6, 203.0.113.5"}, connection},
		// TC4
		{"no header", 1, nil, connection},
		{"empty header", 1, []string{""}, connection},
		{"garbage", 1, []string{"unknown"}, connection},
		{"garbage on the right", 1, []string{"203.0.113.5, unknown"}, connection},
		{"empty entry on the right", 1, []string{"203.0.113.5, "}, connection},
		{"too few entries", 2, []string{"203.0.113.5"}, connection},
		// TC6
		{"mapped IPv4", 1, []string{"::ffff:203.0.113.5"}, "203.0.113.5"},
		{"other mapped IPv4", 1, []string{"::ffff:198.51.100.7"}, "198.51.100.7"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := clientIP(test.proxies, connection+":1234", test.forwardedFor...); got != test.want {
				t.Errorf("address = %q, want %q", got, test.want)
			}
		})
	}
}

// TC5, TC6
func TestClientIPNetworks(t *testing.T) {
	t.Parallel()
	for name, address := range map[string]func(string) string{
		"header":     func(ip string) string { return clientIP(1, connection+":1234", ip) },
		"connection": func(ip string) string { return clientIP(0, "["+ip+"]:1234") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			first, same := address("2001:db8:1:2::1"), address("2001:db8:1:2:ffff:ffff:ffff:ffff")
			if first != same {
				t.Errorf("one /64 has the keys %q and %q", first, same)
			}
			if other := address("2001:db8:1:3::1"); other == first {
				t.Errorf("two /64 networks share the key %q", other)
			}
			if got := address("::ffff:203.0.113.5"); got != "203.0.113.5" {
				t.Errorf("mapped IPv4 address = %q, want 203.0.113.5", got)
			}
		})
	}
}

// TC8
func TestResponsesAreKeptPrivate(t *testing.T) {
	t.Parallel()
	for status, write := range map[int]func(w http.ResponseWriter){
		200: func(w http.ResponseWriter) { WriteJSON(w, 200, nil) },
		401: func(w http.ResponseWriter) { WriteJSON(w, 401, nil) },
		404: func(w http.ResponseWriter) { NotFound(w, nil) },
		405: func(w http.ResponseWriter) { MethodNotAllowed("GET")(w, nil) },
		422: func(w http.ResponseWriter) { WriteInvalid(w, MissingField("body", "name")) },
	} {
		response := httptest.NewRecorder()
		write(response)
		if response.Code != status {
			t.Errorf("status = %d, want %d", response.Code, status)
		}
		// Result has only the headers that were set before the status was sent.
		for name, want := range map[string]string{
			"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff",
		} {
			if got := response.Result().Header.Get(name); got != want {
				t.Errorf("%d: %s = %q, want %q", status, name, got, want)
			}
		}
	}
}
