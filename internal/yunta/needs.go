package yunta

import "strings"

const (
	needsFFmpeg = "ffmpeg on the server"
	needsChrome = "Chrome on the server"
)

// need is something that a feature cannot run without.
type need struct {
	isMet bool
	what  string
}

// unmet names those that the operator still has to set, and is empty when there are
// none.
func unmet(needs ...need) string {
	var missing []string

	for _, one := range needs {
		if !one.isMet {
			missing = append(missing, one.what)
		}
	}

	return strings.Join(missing, " and ")
}
