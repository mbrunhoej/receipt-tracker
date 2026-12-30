package authentication

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

// The introspection rules behind UP2, UP3 and UP16. The services test them through their routes.
func TestValidateToken(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name            string
		status          int
		body            string
		userID          string
		unauthenticated bool
	}{
		{"active", 200, `{"active":true,"id":"7"}`, "7", false},
		{"rejected", 401, "", "", true},
		{"inactive", 200, `{"active":false,"id":"7"}`, "", true},
		{"no id", 200, `{"active":true}`, "", false},
		{"status 500", 500, "", "", false},
		{"not JSON", 200, "text", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var received string
			gateway := httptest.NewServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					received = r.Method + " " + r.RequestURI + " " + r.Header.Get("Authorization")
					w.WriteHeader(test.status)
					_, _ = io.WriteString(w, test.body)
				}))
			userID, err := NewIntrospector(gateway.URL).ValidateToken(t.Context(), "tok-1")
			gateway.Close() // Waits for the handler, so received can be read.
			if want := "POST /authorization-server/introspect Bearer tok-1"; received != want {
				t.Errorf("request = %q, want %q", received, want)
			}
			if userID != test.userID || (err == nil) != (test.userID != "") {
				t.Errorf("got %q, %v, want %q", userID, err, test.userID)
			}
			if got := errors.Is(err, ErrUnauthenticated); got != test.unauthenticated {
				t.Errorf("error = %v, want ErrUnauthenticated: %t", err, test.unauthenticated)
			}
		})
	}
}

// fakeValidator records the token it is given.
type fakeValidator struct {
	userID string
	err    error
	tokens []string
}

func (f *fakeValidator) ValidateToken(_ context.Context, token string) (string, error) {
	f.tokens = append(f.tokens, token)
	return f.userID, f.err
}

// The rules behind UP1, UP2 and UP3
func TestRequire(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, authorization string
		err                 error
		status              int
		body, token, userID string
	}{
		{"accepted", "Bearer tok-1", nil, 200, "", "tok-1", "7"},
		{"lower case scheme", "bearer tok-1", nil, 200, "", "tok-1", "7"},
		{"rejected", "Bearer tok-1", ErrUnauthenticated, 401, "Unauthenticated", "tok-1", ""},
		{"failed", "Bearer tok-1", errors.New("cause"), 500, "Internal server error.", "tok-1", ""},
		{"no header", "", nil, 401, `{"detail":"Not authenticated"}`, "", ""},
		{"other scheme", "Basic abc", nil, 401, `{"detail":"Not authenticated"}`, "", ""},
		{"no token", "Bearer ", nil, 401, `{"detail":"Not authenticated"}`, "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			tokens := &fakeValidator{userID: "7", err: test.err}
			userID := ""
			handler := Require(tokens,
				func(w http.ResponseWriter, status int, message string) {
					w.WriteHeader(status)
					_, _ = io.WriteString(w, message)
				},
				func(_ http.ResponseWriter, _ *http.Request, id string) { userID = id })
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			request.Header.Set("Authorization", test.authorization)
			response := httptest.NewRecorder()
			handler(response, request)

			if response.Code != test.status || trimmed(response) != test.body {
				t.Errorf("got %d %s, want %d %s", response.Code, response.Body, test.status, test.body)
			}
			if userID != test.userID {
				t.Errorf("next got user %q, want %q", userID, test.userID)
			}
			challenge := response.Header().Get("WWW-Authenticate")
			if test.token == "" {
				if len(tokens.tokens) != 0 || challenge != "Bearer" {
					t.Errorf("validated %q, WWW-Authenticate = %q, want nothing and Bearer",
						tokens.tokens, challenge)
				}
			} else if len(tokens.tokens) != 1 || tokens.tokens[0] != test.token {
				t.Errorf("validated %q, want only %q", tokens.tokens, test.token)
			}
		})
	}
}

// trimmed leaves out the line break that a JSON encoder adds.
func trimmed(response *httptest.ResponseRecorder) string {
	body := response.Body.String()
	if len(body) > 0 && body[len(body)-1] == '\n' {
		return body[:len(body)-1]
	}
	return body
}

// checked returns token_checks_total by result.
func checked(t *testing.T) map[string]float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]float64{}
	for _, family := range families {
		if family.GetName() == "token_checks_total" {
			for _, series := range family.GetMetric() {
				counts[series.GetLabel()[0].GetValue()] = series.GetCounter().GetValue()
			}
		}
	}
	return counts
}

// Metrics TC13. Not parallel, because the metrics belong to the whole process.
func TestTokenChecksAreCounted(t *testing.T) {
	for _, test := range []struct {
		result, authorization string
		err                   error
	}{
		{"valid", "Bearer tok-1", nil},
		{"missing", "", nil},
		{"missing", "Basic abc", nil},
		{"rejected", "Bearer tok-1", ErrUnauthenticated},
		{"error", "Bearer tok-1", errors.New("the gateway is down")},
	} {
		before := checked(t)
		if len(before) != 4 {
			t.Fatalf("results = %v, want all four from the start", before)
		}
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Header.Set("Authorization", test.authorization)
		Require(&fakeValidator{userID: "7", err: test.err},
			func(w http.ResponseWriter, status int, _ string) { w.WriteHeader(status) },
			func(http.ResponseWriter, *http.Request, string) {}).
			ServeHTTP(httptest.NewRecorder(), request)
		before[test.result]++
		if after := checked(t); !maps.Equal(after, before) {
			t.Errorf("%s, %v: results = %v, want %v", test.authorization, test.err, after, before)
		}
	}
}
