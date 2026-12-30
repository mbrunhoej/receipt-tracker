package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"log"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const jsonType = "application/json"

// received is a request as it arrived at an upstream.
type received struct {
	method string
	uri    string
	host   string
	header http.Header
	body   []byte
}

// upstream stands in for a service behind the gateway and records what reaches it.
type upstream struct {
	server   *httptest.Server
	mu       sync.Mutex
	requests []received
}

func newUpstream(t *testing.T, respond http.HandlerFunc) *upstream {
	t.Helper()
	u := &upstream{}
	u.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("upstream could not read the body: %v", err)
		}
		u.mu.Lock()
		u.requests = append(u.requests,
			received{r.Method, r.RequestURI, r.Host, r.Header.Clone(), body})
		u.mu.Unlock()
		respond(w, r)
	}))
	t.Cleanup(u.server.Close)
	return u
}

func (u *upstream) address() string {
	return u.server.Listener.Addr().String()
}

func (u *upstream) all() []received {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.requests)
}

// last fails the test unless exactly count requests arrived, and returns the last one.
func (u *upstream) last(t *testing.T, count int) received {
	t.Helper()
	requests := u.all()
	if len(requests) != count {
		t.Fatalf("upstream received %d requests, want %d", len(requests), count)
	}
	return requests[count-1]
}

func (u *upstream) assertUntouched(t *testing.T) {
	t.Helper()
	if requests := u.all(); len(requests) != 0 {
		t.Errorf("upstream received %s %s, want nothing", requests[0].method, requests[0].uri)
	}
}

func reply(status int, contentType, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		if body != "" {
			_, _ = io.WriteString(w, body)
		}
	}
}

func startHandler(t *testing.T, handler http.Handler) string {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

// startGateway serves the gateway on a real listener and returns its URL.
func startGateway(t *testing.T, services map[string]string) string {
	t.Helper()
	return startHandler(t, newAPI(configuration{version: "1.2.3", services: services}))
}

type response struct {
	status int
	header http.Header
	body   []byte
}

// send neither follows redirects nor adds or decodes a content encoding.
func send(t *testing.T, method, url string, header http.Header, body []byte) response {
	t.Helper()
	request, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range header {
		request.Header[name] = values
	}
	request.Host = header.Get("Host")
	transport := &http.Transport{DisableCompression: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	result, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Body.Close() }()
	content, err := io.ReadAll(result.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{result.StatusCode, result.Header, content}
}

func get(t *testing.T, url string) response {
	t.Helper()
	return send(t, http.MethodGet, url, nil, nil)
}

func decode(t *testing.T, body []byte) any {
	t.Helper()
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		t.Fatalf("body is not JSON: %v: %q", err, body)
	}
	return value
}

func assertJSON(t *testing.T, got response, status int, want string) {
	t.Helper()
	if got.status != status {
		t.Errorf("status = %d, want %d", got.status, status)
	}
	if contentType := got.header.Get("Content-Type"); contentType != jsonType {
		t.Errorf("Content-Type = %q, want %s", contentType, jsonType)
	}
	if !reflect.DeepEqual(decode(t, got.body), decode(t, []byte(want))) {
		t.Errorf("body = %s, want %s", got.body, want)
	}
}

func assertBytes(t *testing.T, what string, got, want []byte) {
	t.Helper()
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs: got %d bytes, want %d", what, len(got), len(want))
	}
}

func assertHeader(t *testing.T, got http.Header, name string, want ...string) {
	t.Helper()
	if values := got.Values(name); !slices.Equal(values, want) {
		t.Errorf("%s = %q, want %q", name, values, want)
	}
}

// TC1
func TestForwardsToService(t *testing.T) {
	const user = `{"id":7,"username":"alice","password_hash":"$2b$12$abc"}`
	users := newUpstream(t, reply(200, jsonType, user))
	gateway := startGateway(t, map[string]string{"user-manager": users.address()})

	assertJSON(t, get(t, gateway+"/user-manager/user/alice"), 200, user)
	if got := users.last(t, 1); got.method != http.MethodGet || got.uri != "/user/alice" {
		t.Errorf("upstream received %s %s, want GET /user/alice", got.method, got.uri)
	}
}

// TC2
func TestForwardsOnlyToNamedService(t *testing.T) {
	tests := []struct {
		path, wantA, wantB string
	}{
		{"/A/x", "/x", ""},
		{"/B/x", "", "/x"},
		{"/A/B/x", "/B/x", ""},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			a := newUpstream(t, reply(200, "text/plain", "from A"))
			b := newUpstream(t, reply(200, "text/plain", "from B"))
			gateway := startGateway(t, map[string]string{"A": a.address(), "B": b.address()})

			got := get(t, gateway+test.path)
			hit, other, uri, body := a, b, test.wantA, "from A"
			if test.wantB != "" {
				hit, other, uri, body = b, a, test.wantB, "from B"
			}
			if got.status != 200 || string(got.body) != body {
				t.Errorf("response = %d %q, want 200 %q", got.status, got.body, body)
			}
			if request := hit.last(t, 1); request.uri != uri {
				t.Errorf("uri = %q, want %q", request.uri, uri)
			}
			other.assertUntouched(t)
		})
	}
}

// TC3
func TestUnknownService(t *testing.T) {
	for _, path := range []string{"/nope/x", "/user-manager-evil/x"} {
		t.Run(path, func(t *testing.T) {
			users := newUpstream(t, reply(200, jsonType, `{}`))
			gateway := startGateway(t, map[string]string{"user-manager": users.address()})
			assertJSON(t, get(t, gateway+path), 404, `{"detail":"Service not found"}`)
			users.assertUntouched(t)
		})
	}
}

// TC4, TC6 and the first half of TC7
func TestPathArrivesUnchanged(t *testing.T) {
	for _, path := range []string{
		// TC4
		"/", "/user/alice/",
		// TC6
		"/user/a%2Fb", "/user/a%3Fx=1", "/user/a%20b", "/user/%C3%A9", "/user/100%25",
		// TC7
		"//user/alice",
	} {
		t.Run(path, func(t *testing.T) {
			users := newUpstream(t, reply(200, jsonType, `{"ok":true}`))
			gateway := startGateway(t, map[string]string{"user-manager": users.address()})
			assertJSON(t, get(t, gateway+"/user-manager"+path), 200, `{"ok":true}`)
			if got := users.last(t, 1); got.uri != path {
				t.Errorf("uri = %q, want %q", got.uri, path)
			}
		})
	}
}

// TC5
func TestServiceWithoutTrailingSlash(t *testing.T) {
	users := newUpstream(t, reply(200, jsonType, `{}`))
	gateway := startGateway(t, map[string]string{"user-manager": users.address()})
	got := get(t, gateway+"/user-manager")
	if got.status != 404 {
		t.Errorf("status = %d, want 404", got.status)
	}
	assertHeader(t, got.header, "Location")
	users.assertUntouched(t)
}

// TC7
func TestDotSegmentsStayWithinService(t *testing.T) {
	users := newUpstream(t, reply(200, jsonType, `{}`))
	receipts := newUpstream(t, reply(200, jsonType, `{}`))
	gateway := startGateway(t, map[string]string{
		"user-manager": users.address(), "receipt-manager": receipts.address(),
	})
	got := get(t, gateway+"/user-manager/%2e%2e/receipt-manager/receipts")
	if got.status >= 300 && got.status < 400 || got.status >= 500 {
		t.Errorf("status = %d, want neither a redirect nor a server error", got.status)
	}
	receipts.assertUntouched(t)
}

// TC8
func TestQueryArrivesUnchanged(t *testing.T) {
	for _, query := range []string{"a=1&a=2&empty=&q=x%26y%2Bz+w", "a=1;b=2"} {
		t.Run(query, func(t *testing.T) {
			receipts := newUpstream(t, reply(200, jsonType, `{}`))
			gateway := startGateway(t, map[string]string{"receipt-manager": receipts.address()})
			if got := get(t, gateway+"/receipt-manager/receipts?"+query); got.status != 200 {
				t.Errorf("status = %d, want 200", got.status)
			}
			if got := receipts.last(t, 1); got.uri != "/receipts?"+query {
				t.Errorf("uri = %q, want %q", got.uri, "/receipts?"+query)
			}
		})
	}
}

// TC9, TC10
func TestIntrospection(t *testing.T) {
	const active, invalid = `{"active":true,"id":7}`, `{"detail":"Invalid token"}`
	auth := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			reply(401, jsonType, invalid)(w, r)
			return
		}
		reply(200, jsonType, active)(w, r)
	})
	gateway := startGateway(t, map[string]string{"authorization-server": auth.address()})
	url := gateway + "/authorization-server/introspect"

	// TC9
	header := http.Header{
		"Authorization": {"Bearer a.b-c_d"},
		"Content-Type":  {"application/x-www-form-urlencoded"},
		"Accept":        {jsonType},
	}
	assertJSON(t, send(t, http.MethodPost, url, header, nil), 200, active)
	got := auth.last(t, 1)
	if got.method != http.MethodPost || got.uri != "/introspect" {
		t.Errorf("upstream received %s %s, want POST /introspect", got.method, got.uri)
	}
	for name, values := range header {
		assertHeader(t, got.header, name, values...)
	}
	assertBytes(t, "upstream body", got.body, nil)

	// TC10
	header.Del("Authorization")
	assertJSON(t, send(t, http.MethodPost, url, header, nil), 401, invalid)
	assertHeader(t, auth.last(t, 2).header, "Authorization")
}

// TC11
func TestBodyArrivesUnchanged(t *testing.T) {
	everyByte := make([]byte, 256)
	for i := range everyByte {
		everyByte[i] = byte(i)
	}
	large := bytes.Repeat(everyByte, 5<<20/len(everyByte))

	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	part, err := writer.CreateFormFile("file", "receipt.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(everyByte); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	bodies := []struct {
		name, contentType string
		body              []byte
	}{
		{"every byte", "application/octet-stream", everyByte},
		{"5 MB", "application/octet-stream", large},
		{"multipart", writer.FormDataContentType(), form.Bytes()},
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
		for _, test := range bodies {
			t.Run(method+" "+test.name, func(t *testing.T) {
				files := newUpstream(t, reply(201, jsonType, `{"id":1}`))
				gateway := startGateway(t, map[string]string{"file-vault": files.address()})
				header := http.Header{"Content-Type": {test.contentType}}
				assertJSON(t, send(t, method, gateway+"/file-vault/files", header, test.body),
					201, `{"id":1}`)
				got := files.last(t, 1)
				if got.method != method {
					t.Errorf("method = %s, want %s", got.method, method)
				}
				assertHeader(t, got.header, "Content-Type", test.contentType)
				assertBytes(t, "upstream body", got.body, test.body)
			})
		}
	}
}

// TC12
func TestMethods(t *testing.T) {
	tests := []struct {
		method, body string
	}{
		{http.MethodGet, ""},
		{http.MethodPost, ""},
		{http.MethodPut, ""},
		{http.MethodDelete, ""},
		{http.MethodDelete, `{"ids":[1,2]}`},
		{http.MethodPatch, ""},
		{http.MethodOptions, ""},
		{http.MethodHead, ""},
	}
	for _, test := range tests {
		t.Run(test.method+" "+test.body, func(t *testing.T) {
			receipts := newUpstream(t, reply(200, jsonType, `{}`))
			gateway := startGateway(t, map[string]string{"receipt-manager": receipts.address()})
			got := send(t, test.method, gateway+"/receipt-manager/receipts", nil, []byte(test.body))
			if got.status != 200 {
				t.Errorf("status = %d, want 200", got.status)
			}
			request := receipts.last(t, 1)
			if request.method != test.method {
				t.Errorf("method = %s, want %s", request.method, test.method)
			}
			assertBytes(t, "upstream body", request.body, []byte(test.body))
		})
	}
}

// TC13
func TestResponsePassesThrough(t *testing.T) {
	tests := []struct {
		name, contentType, body string
		status                  int
	}{
		{"401", jsonType, `{"detail":"Not authenticated"}`, 401},
		{"404", jsonType, `{"error":"User not found"}`, 404},
		{"422", jsonType, `{"detail":[{"loc":["body","name"],"msg":"missing"}]}`, 422},
		{"500 JSON", jsonType, `{"detail":"broken"}`, 500},
		{"500 text", "text/plain; charset=utf-8", "Internal Server Error", 500},
		{"204", "", "", 204},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("WWW-Authenticate", "Bearer")
				w.Header().Add("Set-Cookie", "a=1; HttpOnly")
				w.Header().Add("Set-Cookie", "b=2")
				reply(test.status, test.contentType, test.body)(w, r)
			})
			gateway := startGateway(t, map[string]string{"service": service.address()})
			got := get(t, gateway+"/service/x")
			if got.status != test.status || string(got.body) != test.body {
				t.Errorf("response = %d %q, want %d %q", got.status, got.body, test.status, test.body)
			}
			if contentType := got.header.Get("Content-Type"); contentType != test.contentType {
				t.Errorf("Content-Type = %q, want %q", contentType, test.contentType)
			}
			assertHeader(t, got.header, "WWW-Authenticate", "Bearer")
			assertHeader(t, got.header, "Set-Cookie", "a=1; HttpOnly", "b=2")
		})
	}
}

// TC14
func TestBinaryResponse(t *testing.T) {
	image := []byte("\x89PNG\r\n\x1a\n\x00\xff\xfe\x80\xc3\x28")
	files := newUpstream(t, reply(200, "image/png", string(image)))
	gateway := startGateway(t, map[string]string{"file-vault": files.address()})
	got := get(t, gateway+"/file-vault/files/1")
	if got.status != 200 {
		t.Errorf("status = %d, want 200", got.status)
	}
	assertHeader(t, got.header, "Content-Type", "image/png")
	assertBytes(t, "body", got.body, image)
	// The client sent no Accept-Encoding, so the gateway must not ask for one.
	assertHeader(t, files.last(t, 1).header, "Accept-Encoding")
}

// TC14
func TestCompressedResponse(t *testing.T) {
	const plain = `{"name":"Kettle"}`
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := io.WriteString(writer, plain); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	receipts := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		reply(200, jsonType, compressed.String())(w, r)
	})
	gateway := startGateway(t, map[string]string{"receipt-manager": receipts.address()})
	got := send(t, http.MethodGet, gateway+"/receipt-manager/receipts",
		http.Header{"Accept-Encoding": {"gzip"}}, nil)
	assertHeader(t, receipts.last(t, 1).header, "Accept-Encoding", "gzip")
	assertHeader(t, got.header, "Content-Encoding", "gzip")
	assertBytes(t, "body", got.body, compressed.Bytes())
}

// TC15
func TestRedirectIsNotFollowed(t *testing.T) {
	second := newUpstream(t, reply(200, jsonType, `{}`))
	location := "http://" + second.address() + "/elsewhere?a=1"
	first := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", location)
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	gateway := startGateway(t, map[string]string{"first": first.address()})
	got := send(t, http.MethodPost, gateway+"/first/x", nil, []byte("body"))
	if got.status != 307 {
		t.Errorf("status = %d, want 307", got.status)
	}
	assertHeader(t, got.header, "Location", location)
	first.last(t, 1)
	second.assertUntouched(t)
}

// closedAddress returns an address that nothing listens on.
func closedAddress() string {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	return server.Listener.Addr().String()
}

// TC16
func TestUnreachableService(t *testing.T) {
	address := closedAddress()
	healthy := newUpstream(t, reply(200, jsonType, `{"ok":true}`))
	gateway := startGateway(t, map[string]string{"down": address, "healthy": healthy.address()})
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			var body []byte
			if method == http.MethodPost {
				body = []byte("body")
			}
			got := send(t, method, gateway+"/down/x", nil, body)
			assertJSON(t, got, 502, `{"detail":"Service is unavailable"}`)
			for _, leak := range []string{address, "127.0.0.1", "dial", "refused"} {
				if strings.Contains(string(got.body), leak) {
					t.Errorf("body %s contains %q", got.body, leak)
				}
			}
		})
	}
	assertJSON(t, get(t, gateway+"/healthy/x"), 200, `{"ok":true}`)
}

// TC17
func TestServiceThatNeverAnswers(t *testing.T) {
	release := make(chan struct{})
	slow := newUpstream(t, func(http.ResponseWriter, *http.Request) { <-release })
	// Runs before the upstream is closed, which waits for its handlers.
	t.Cleanup(func() { close(release) })

	handler := newAPI(configuration{services: map[string]string{"slow": slow.address()}})
	transport := handler.(*api).proxy.Transport.(*http.Transport)
	if got := transport.ResponseHeaderTimeout; got <= 0 || got > 30*time.Second {
		t.Errorf("default response timeout = %v, want above 0 and at most 30s", got)
	}
	transport.ResponseHeaderTimeout = 100 * time.Millisecond
	got := get(t, startHandler(t, handler)+"/slow/x")
	assertJSON(t, got, 504, `{"detail":"Service did not respond in time"}`)
	slow.last(t, 1)
}

type syncBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

// captureLogs collects what slog and the standard logger write during the test.
func captureLogs(t *testing.T) *syncBuffer {
	t.Helper()
	logs := &syncBuffer{}
	logger, output, flags := slog.Default(), log.Writer(), log.Flags()
	t.Cleanup(func() {
		slog.SetDefault(logger)
		log.SetOutput(output)
		log.SetFlags(flags)
	})
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	log.SetOutput(logs) // SetDefault routes it through slog at info level; keep it separate.
	return logs
}

// TC18
func TestLogsHoldNoSecrets(t *testing.T) {
	const responseMarker = "marker-password-hash"
	respond := func(status int) http.HandlerFunc {
		return reply(status, jsonType, `{"password_hash":"`+responseMarker+`"}`)
	}
	ok, unauthorized := newUpstream(t, respond(200)), newUpstream(t, respond(401))
	tests := []struct {
		name, address string
		upstream      *upstream
		status        int
	}{
		{"200", ok.address(), ok, 200},
		{"401", unauthorized.address(), unauthorized, 401},
		{"unreachable", closedAddress(), nil, 502},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			logs := captureLogs(t)
			gateway := startGateway(t, map[string]string{"service": test.address})
			got := send(t, http.MethodPost, gateway+"/service/x?token=marker-query", http.Header{
				"Authorization": {"Bearer marker-authorization"},
				"Cookie":        {"session=marker-cookie"},
			}, []byte("password=marker-body"))
			if got.status != test.status {
				t.Errorf("status = %d, want %d", got.status, test.status)
			}
			if test.upstream != nil {
				if !strings.Contains(string(got.body), responseMarker) {
					t.Errorf("body = %s, want the password hash", got.body)
				}
				request := test.upstream.last(t, 1)
				assertHeader(t, request.header, "Authorization", "Bearer marker-authorization")
				assertHeader(t, request.header, "Cookie", "session=marker-cookie")
				assertBytes(t, "upstream body", request.body, []byte("password=marker-body"))
			}
			output := logs.String()
			if output == "" {
				t.Error("nothing was logged")
			}
			for _, marker := range []string{
				"marker-authorization", "marker-cookie", "marker-body", "marker-query", responseMarker,
			} {
				if strings.Contains(output, marker) {
					t.Errorf("logs contain %s: %s", marker, output)
				}
			}
		})
	}
}

// TC22
func TestRootPath(t *testing.T) {
	for _, prefix := range []string{"", "/api/gateway"} {
		t.Run("prefix "+prefix, func(t *testing.T) {
			users := newUpstream(t, reply(200, jsonType, `{}`))
			gateway := startHandler(t, newAPI(configuration{
				rootPath: "/api/gateway",
				services: map[string]string{"user-manager": users.address()},
			}))
			assertJSON(t, get(t, gateway+prefix+"/user-manager/user/a%2Fb"), 200, `{}`)
			if got := users.last(t, 1); got.uri != "/user/a%2Fb" {
				t.Errorf("uri = %q, want /user/a%%2Fb", got.uri)
			}
		})
	}
}

// TC23
func TestRoot(t *testing.T) {
	users := newUpstream(t, reply(200, jsonType, `{}`))
	gateway := startHandler(t, newAPI(configuration{
		rootPath: "/api/gateway",
		version:  "1.2.3",
		services: map[string]string{"user-manager": users.address()},
	}))

	assertJSON(t, get(t, gateway+"/"), 200, `{"version":"1.2.3","root_path":"/api/gateway"}`)
	if got := send(t, http.MethodHead, gateway+"/", nil, nil); got.status != 200 || len(got.body) != 0 {
		t.Errorf("HEAD response = %d %q, want 200 without a body", got.status, got.body)
	}
	got := send(t, http.MethodPost, gateway+"/", nil, nil)
	if got.status != 405 {
		t.Errorf("POST status = %d, want 405", got.status)
	}
	assertHeader(t, got.header, "Allow", "GET, HEAD")
	users.assertUntouched(t)
}

// TC24
func TestForwardingHeaders(t *testing.T) {
	names := []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"}
	tests := []struct {
		name   string
		header http.Header
	}{
		{"present", http.Header{
			"Host":              {"receipts.example"},
			"Forwarded":         {"for=203.0.113.9;proto=https"},
			"X-Forwarded-For":   {"203.0.113.9, 10.0.0.1"},
			"X-Forwarded-Host":  {"receipts.example"},
			"X-Forwarded-Proto": {"https"},
		}},
		{"absent", http.Header{"Host": {"receipts.example"}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			users := newUpstream(t, reply(200, jsonType, `{}`))
			gateway := startGateway(t, map[string]string{"user-manager": users.address()})
			assertJSON(t, send(t, http.MethodGet, gateway+"/user-manager/", test.header, nil), 200, `{}`)
			got := users.last(t, 1)
			if got.host != "receipts.example" {
				t.Errorf("Host = %q, want receipts.example", got.host)
			}
			for _, name := range names {
				assertHeader(t, got.header, name, test.header.Values(name)...)
			}
		})
	}
}
