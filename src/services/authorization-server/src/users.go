package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"common/metrics"
	"common/servicekey"
)

// userManager is limited by the context of each request.
var userManager = &http.Client{Transport: metrics.Transport("user-manager")}

type user struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"password_hash"`
}

// userClient looks users up in user-manager, through the gateway.
type userClient struct {
	gatewayURL string
	serviceKey string
}

// GetUser never puts a response body in an error, because it can hold a password hash.
func (c userClient) GetUser(ctx context.Context, username string) (user, error) {
	if !isAlphanumeric(username) {
		return user{}, errUserNotFound
	}
	address := strings.TrimSuffix(c.gatewayURL, "/") + "/user-manager/user/" + url.PathEscape(username)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return user{}, err
	}
	request.Header.Set(servicekey.Header, c.serviceKey)
	response, err := userManager.Do(request)
	if err != nil {
		return user{}, err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return user{}, errUserNotFound
	default:
		return user{}, fmt.Errorf("user-manager answered with status %d", response.StatusCode)
	}

	var found user
	if err := json.NewDecoder(io.LimitReader(response.Body, maxBodyBytes)).Decode(&found); err != nil {
		return user{}, fmt.Errorf("reading the answer from user-manager: %w", err)
	}
	if found.ID == 0 || found.PasswordHash == "" {
		return user{}, errors.New("the answer from user-manager is incomplete")
	}
	return found, nil
}

// isAlphanumeric reports whether user-manager could have accepted the name. Escaping other names
// is not enough, because the gateway unescapes the path before it forwards the request.
func isAlphanumeric(username string) bool {
	return !strings.ContainsFunc(username, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
}
