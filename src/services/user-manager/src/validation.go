package main

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The "400: " prefix and the spelling are what clients have always been sent.
var (
	errUsernameCharacters = errors.New("400: Username must be alpha numeric.")
	errUsernameStart      = errors.New("400: Username must start with a letter.")
	errUsernameShort      = errors.New("400: Username must have a lenght of at least 2 digits.")
	errUsernameLong       = errors.New("400: Username must have a lenght of maximum 14 digits.")
	errPasswordEncoding   = errors.New("400: Password must be valid UTF-8.")
	errPasswordShort      = errors.New("400: Password must have a lenght of at least 8 digits.")
	errPasswordLong       = errors.New("400: Password must have a lenght of maximum 63 digits.")
	errPasswordSpace      = errors.New("400: Password must not contain empty space.")
	errPasswordBytes      = errors.New("400: Password must not be longer than 72 bytes.")
)

// maxPasswordBytes is the most bcrypt can hash. Characters outside ASCII take several bytes,
// so a password can exceed it while being within the character limit.
const maxPasswordBytes = 72

func validateUsername(username string) error {
	// Invalid UTF-8 decodes to U+FFFD, which is neither a letter nor a number.
	for _, r := range username {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			return errUsernameCharacters
		}
	}
	first, _ := utf8.DecodeRuneInString(username)
	length := utf8.RuneCountInString(username)
	switch {
	case !unicode.IsLetter(first):
		return errUsernameStart
	case length < 2:
		return errUsernameShort
	case length > 14:
		return errUsernameLong
	}
	return nil
}

func validatePassword(password string) error {
	length := utf8.RuneCountInString(password)
	switch {
	case !utf8.ValidString(password):
		return errPasswordEncoding
	case length < 8:
		return errPasswordShort
	case length > 63:
		return errPasswordLong
	case strings.Contains(password, " "):
		return errPasswordSpace
	case len(password) > maxPasswordBytes:
		return errPasswordBytes
	}
	return nil
}
