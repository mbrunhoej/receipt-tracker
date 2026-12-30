package main

import (
	"crypto/rand"

	"github.com/golang-jwt/jwt/v5"
)

// createToken signs a token for the user. It has no expiry, because the token store decides
// how long a token lives. The random jti keeps every login's token different; without it, a new
// login would bring back the user's expired tokens.
func createToken(user user, key string) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"id":       user.ID,
		"username": user.Username,
		"jti":      rand.Text(),
	}).SignedString([]byte(key))
}

func verifyToken(token, key string) error {
	_, err := jwt.Parse(
		token,
		func(*jwt.Token) (any, error) { return []byte(key), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
	)
	return err
}
