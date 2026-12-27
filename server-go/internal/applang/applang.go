// Package applang holds the languages the panel ships in.
//
// The API validates the language of a user profile and of a push subscription.
// Until #2572 both checks were a chain of string comparisons written inline in
// two handlers, so adding a language meant editing three expressions in two
// files and keeping their error messages in sync by hand. They drifted: one of
// them already told the client "Expected 'auto' | 'es' | 'en' | 'ru'" while the
// code also accepted "zh".
//
// The list here is the server side of app/src/lib/langs.ts, and
// catalogs_test.go checks it against the catalogs that actually exist in
// app/public/locales, so a new language cannot be half-added.
package applang

import "strings"

// Codes are the languages with a catalog in app/public/locales, in the order
// the selector shows them.
var Codes = []string{"en", "de", "es", "fr", "it", "pt", "ru", "zh", "ja", "ko"}

// Auto means "follow the browser" and is only valid as a user preference: a
// push subscription always carries a resolved language, because the server
// composes the notification long after the browser is gone.
const Auto = "auto"

// Valid reports whether code is one of the shipped languages.
func Valid(code string) bool {
	for _, c := range Codes {
		if c == code {
			return true
		}
	}
	return false
}

// ValidChoice reports whether code is a shipped language or "auto".
func ValidChoice(code string) bool { return code == Auto || Valid(code) }

// List renders the accepted values for an error message: "auto|en|de|...".
func List(withAuto bool) string {
	codes := Codes
	if withAuto {
		codes = append([]string{Auto}, codes...)
	}
	return strings.Join(codes, "|")
}
