// Package account renders account details for the page header and settings.
package account

import "strings"

// Profile holds the optional details a user fills in after signing up.
type Profile struct {
	Nickname string
	Locale   string
}

// User is an account. Profile is nil until the user completes onboarding.
type User struct {
	ID      int64
	Email   string
	Profile *Profile
}

// DisplayName returns the name shown in the page header: the nickname when the user
// has set one, otherwise the part of the email address before the @.
func DisplayName(u *User) string {
	if nickname := strings.TrimSpace(u.Profile.Nickname); nickname != "" {
		return nickname
	}
	local, _, _ := strings.Cut(u.Email, "@")
	return local
}

// Locale returns the user's language tag, defaulting to "en".
func Locale(u *User) string {
	if u.Profile == nil || u.Profile.Locale == "" {
		return "en"
	}
	return u.Profile.Locale
}
