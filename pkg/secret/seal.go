package secret

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// A Sealer stores a sensitive literal as a secret owned by an app, so a config
// can carry a reference to it instead of the value.
//
// Only the coordinator implements it, by wrapping its Registry: sealing writes
// to the in-cluster store. A Resolver that isn't a Sealer leaves sensitive
// literals as they are.
type Sealer interface {
	Resolver

	// Seal stores value at path, owned by app, and returns the backend and a
	// reference pinned to the version it wrote, for a config to carry. Storing
	// the value the secret already holds reuses its current version.
	Seal(ctx context.Context, app, path string, value []byte) (backend, ref string, err error)
}

// SealPath returns where the sealed value of an app's env var lives: the app
// name, then the service for a service-scoped var, then the key, each name
// made a valid path segment by PathSegment.
func SealPath(appName, service, key string) string {
	if service == "" {
		return appName + "/" + PathSegment(key)
	}
	return appName + "/" + PathSegment(service) + "/" + PathSegment(key)
}

// TaskSealPath returns where the sealed value of a task's env var lives. The
// extra "tasks" segment keeps it from ever meeting a service's var: no segment
// PathSegment returns holds a slash, so a service path always has three
// segments and a task path four.
func TaskSealPath(appName, task, key string) string {
	return appName + "/tasks/" + PathSegment(task) + "/" + PathSegment(key)
}

// encodedSegmentPrefix starts every segment PathSegment had to encode, and no
// segment it left alone.
const encodedSegmentPrefix = "x-"

// PathSegment turns a name into one segment of a cluster secret path, which
// must match [a-zA-Z0-9][a-zA-Z0-9_-]*. An env var name only has to leave out
// "=", so a name like _API_TOKEN, spring.datasource.password, or web/KEY
// can't be used as it is.
//
// A name that is already a valid segment is used unchanged, so the common
// path reads the way it's written. Any other name, and any name that itself
// starts with "x-", is encoded behind that prefix: letters, digits, and "-"
// stay, "_" doubles, and every other byte becomes "_" and two hex digits.
// Plain segments never carry the prefix and encoded ones always do, and the
// escape can be undone, so two different names never share a segment.
func PathSegment(name string) string {
	if validSegment(name) && !strings.HasPrefix(name, encodedSegmentPrefix) {
		return name
	}
	var b strings.Builder
	b.WriteString(encodedSegmentPrefix)
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case isAlnum(c) || c == '-':
			b.WriteByte(c)
		case c == '_':
			b.WriteString("__")
		default:
			fmt.Fprintf(&b, "_%02X", c)
		}
	}
	return b.String()
}

// SegmentName reverses PathSegment, for messages that name the variable a
// path belongs to. A segment that isn't PathSegment's encoding comes back
// unchanged.
func SegmentName(segment string) string {
	rest, ok := strings.CutPrefix(segment, encodedSegmentPrefix)
	if !ok {
		return segment
	}
	var b strings.Builder
	for i := 0; i < len(rest); i++ {
		if rest[i] != '_' {
			b.WriteByte(rest[i])
			continue
		}
		if i+1 < len(rest) && rest[i+1] == '_' {
			b.WriteByte('_')
			i++
			continue
		}
		if i+2 < len(rest) {
			if v, err := strconv.ParseUint(rest[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		return segment
	}
	return b.String()
}

func validSegment(s string) bool {
	if s == "" || !isAlnum(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if c := s[i]; !isAlnum(c) && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func isAlnum(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}
