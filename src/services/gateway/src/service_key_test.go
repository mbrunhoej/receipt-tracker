package main

import (
	"net/http"
	"strings"
	"testing"
)

// TC37: the gateway carries the key from one service to another, and must not leave it anywhere.
func TestServiceKeyStaysHidden(t *testing.T) {
	const key = "marker-service-key-of-32-characters"
	logs := captureLogs(t)
	ok, failing := newUpstream(t, reply(200, jsonType, `{}`)), newUpstream(t, reply(500, jsonType, `{}`))
	gateway := startGateway(t, map[string]string{
		"ok": ok.address(), "failing": failing.address(), "down": nowhere,
	})
	for service, status := range map[string]int{"ok": 200, "failing": 500, "down": 502, "unknown": 404} {
		got := send(t, http.MethodGet, gateway+"/"+service+"/user/alice", http.Header{"X-Service-Key": {key}}, nil)
		if got.status != status {
			t.Errorf("%s: status = %d, want %d", service, got.status, status)
		}
		var headers strings.Builder
		if err := got.header.Write(&headers); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(headers.String()+string(got.body), key) {
			t.Errorf("%s: the response contains the key", service)
		}
	}
	for _, upstream := range []*upstream{ok, failing} {
		assertHeader(t, upstream.last(t, 1).header, "X-Service-Key", key)
	}
	if logs.String() == "" {
		t.Error("nothing was logged")
	}
	if strings.Contains(logs.String(), key) {
		t.Errorf("the logs contain the key: %s", logs)
	}
	if strings.Contains(scrape(t).text, key) {
		t.Error("a metric contains the key")
	}
}
