package config

import (
	"os"
	"regexp"
)

// placeholderRE matches ${VAR} and ${VAR:-fallback}. The fallback may contain
// colons (e.g. ":8080") so it is everything after ":-" up to the closing brace.
var placeholderRE = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::-([^}]*))?\}`)

// interpolate expands ${VAR} and ${VAR:-fallback} placeholders in s using the
// process environment. Unset variables without a fallback expand to empty.
func interpolate(s string) string {
	return placeholderRE.ReplaceAllStringFunc(s, func(match string) string {
		sub := placeholderRE.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		if val, ok := os.LookupEnv(sub[1]); ok {
			return val
		}
		if hasFallback(match) {
			return sub[2]
		}
		return ""
	})
}

// hasFallback reports whether match used the ${VAR:-...} form, including an
// empty fallback (${VAR:-}).
func hasFallback(match string) bool {
	for i := 0; i+1 < len(match); i++ {
		if match[i] == ':' && match[i+1] == '-' {
			return true
		}
	}
	return false
}

func interpolatePtr(p *string) {
	if p == nil {
		return
	}
	*p = interpolate(*p)
}
