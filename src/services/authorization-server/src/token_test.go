package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The tests sign and decode tokens with the standard library only, so that they do not depend on
// the JWT package they check.

func encodeSegment(data string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(data))
}

func decodeSegment(t *testing.T, segment string) string {
	t.Helper()
	data, err := base64.RawURLEncoding.DecodeString(segment)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func signature(newHash func() hash.Hash, key, signed string) string {
	mac := hmac.New(newHash, []byte(key))
	mac.Write([]byte(signed))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func signedToken(newHash func() hash.Hash, algorithm, key, claims string) string {
	signed := encodeSegment(fmt.Sprintf(`{"alg":%q,"typ":"JWT"}`, algorithm)) + "." + encodeSegment(claims)
	return signed + "." + signature(newHash, key, signed)
}

func assertRejected(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", response.Code)
	}
	body, ok := decode(t, response.Body.String()).(map[string]any)
	if !ok {
		t.Fatalf("body is not an object: %s", response.Body)
	}
	if body["active"] != false {
		t.Errorf("active = %v, want false", body["active"])
	}
	if id, ok := body["id"]; ok {
		t.Errorf("the body holds the id %v", id)
	}
}

// TC2
func TestIssuedTokenContent(t *testing.T) {
	handler := newHandler(newGateway(t, serveAlice()).url, &fakeStore{})
	token := issuedToken(t, send(handler, loginRequest("alice", testPassword)))
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("the token has %d parts, want 3", len(parts))
	}
	if want := signature(sha256.New, testKey, parts[0]+"."+parts[1]); parts[2] != want {
		t.Errorf("signature = %s, want %s", parts[2], want)
	}

	headerText, claimsText := decodeSegment(t, parts[0]), decodeSegment(t, parts[1])
	var header, claims map[string]any
	if err := json.Unmarshal([]byte(headerText), &header); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(claimsText), &claims); err != nil {
		t.Fatal(err)
	}
	if header["alg"] != "HS256" {
		t.Errorf("alg = %v, want HS256", header["alg"])
	}
	if claims["id"] != float64(7) {
		t.Errorf("id = %#v, want the number 7", claims["id"])
	}
	if claims["username"] != "alice" {
		t.Errorf("username = %v, want alice", claims["username"])
	}
	if jti, _ := claims["jti"].(string); jti == "" {
		t.Errorf("jti = %v, want a non-empty string", claims["jti"])
	}
	if _, ok := claims["password_hash"]; ok {
		t.Error("the token holds password_hash")
	}
	for _, secret := range []string{testHash, "$2"} {
		if strings.Contains(headerText+claimsText, secret) {
			t.Errorf("the token contains %q: %s", secret, claimsText)
		}
	}
}

// TC14
func TestIntrospectInvalidStoredToken(t *testing.T) {
	const claims = `{"id":7,"username":"alice"}`
	parts := strings.Split(pythonToken, ".")
	expiring := func(offset time.Duration) string {
		return fmt.Sprintf(`{"id":7,"username":"alice","exp":%d}`, time.Now().Add(offset).Unix())
	}
	introspect := func(token string) *httptest.ResponseRecorder {
		handler := newHandler("", storeWith(map[string]string{token: "7"}))
		return send(handler, introspectRequest("Bearer "+token))
	}

	for name, token := range map[string]string{
		"garbage":         "garbage",
		"changed payload": parts[0] + "." + encodeSegment(`{"id":8,"username":"bob"}`) + "." + parts[2],
		"another key":     signedToken(sha256.New, "HS256", "another-key", claims),
		"alg none":        encodeSegment(`{"alg":"none","typ":"JWT"}`) + "." + encodeSegment(claims) + ".",
		"HS512":           signedToken(sha512.New, "HS512", testKey, claims),
		"expired":         signedToken(sha256.New, "HS256", testKey, expiring(-time.Hour)),
	} {
		t.Run(name, func(t *testing.T) { assertRejected(t, introspect(token)) })
	}
	// Control: the helper makes valid tokens, so the rejections above are for the right reason.
	t.Run("not yet expired", func(t *testing.T) {
		token := signedToken(sha256.New, "HS256", testKey, expiring(time.Hour))
		assertJSON(t, introspect(token), http.StatusOK, aliceActiveBody)
	})
}
