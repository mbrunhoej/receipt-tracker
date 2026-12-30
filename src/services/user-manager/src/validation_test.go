package main

import (
	"strings"
	"testing"
)

const (
	usernameCharacters = "400: Username must be alpha numeric."
	usernameStart      = "400: Username must start with a letter."
	usernameShort      = "400: Username must have a lenght of at least 2 digits."
	usernameLong       = "400: Username must have a lenght of maximum 14 digits."
	passwordShort      = "400: Password must have a lenght of at least 8 digits."
	passwordLong       = "400: Password must have a lenght of maximum 63 digits."
	passwordSpace      = "400: Password must not contain empty space."
)

type validationTest struct {
	name, value, want string // An empty want means the value is valid.
}

func runValidationTests(t *testing.T, validate func(string) error, tests []validationTest) {
	t.Helper()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := ""
			if err := validate(test.value); err != nil {
				got = err.Error()
			}
			if got != test.want {
				t.Errorf("error for %q = %q, want %q", test.value, got, test.want)
			}
		})
	}
}

func TestValidateUsername(t *testing.T) {
	t.Parallel()
	runValidationTests(t, validateUsername, []validationTest{
		// TC8
		{"underscore", "bad_name", usernameCharacters},
		{"space inside", "al ice", usernameCharacters},
		{"only a space", " ", usernameCharacters},
		{"digit", "1", usernameStart},
		{"one letter", "a", usernameShort},
		{"15 letters", strings.Repeat("a", 15), usernameLong},
		// TC9
		{"2 letters", "ab", ""},
		{"14 letters", strings.Repeat("a", 14), ""},
		{"letter and digit", "a1", ""},
		// TC10
		{"14 two-byte letters", strings.Repeat("å", 14), ""},
		{"15 two-byte letters", strings.Repeat("å", 15), usernameLong},
		{"1 two-byte letter", "å", usernameShort},
		{"combining accent", "e\u0301", usernameCharacters},
		// TC11
		{"superscript first", "²a", usernameStart},
		{"fraction first", "½a", usernameStart},
	})
}

func TestValidatePassword(t *testing.T) {
	t.Parallel()
	runValidationTests(t, validatePassword, []validationTest{
		// TC12
		{"5 characters", "12345", passwordShort},
		{"7 characters", "1234567", passwordShort},
		{"8 characters", "12345678", ""},
		{"63 characters", strings.Repeat("a", 63), ""},
		{"64 characters", strings.Repeat("a", 64), passwordLong},
		{"space", "abc defg", passwordSpace},
		{"short with a space", "a b", passwordShort},
		{"5 two-byte characters", "ååååå", passwordShort},
		{"7 two-byte characters", strings.Repeat("å", 7), passwordShort},
		{"8 two-byte characters", strings.Repeat("å", 8), ""},
		// TC13
		{"72 bytes", strings.Repeat("é", 36), ""},
		{"74 bytes", strings.Repeat("é", 37), "400: Password must not be longer than 72 bytes."},
	})
}
