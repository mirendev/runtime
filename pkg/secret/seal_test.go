package secret_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"miren.dev/runtime/pkg/secret"
	"miren.dev/runtime/pkg/secret/cluster"
)

// Every env var name has to land on a path the cluster backend accepts, and two
// different names must never land on the same one.
func TestPathSegmentIsValidAndInjective(t *testing.T) {
	names := []string{
		"DATABASE_URL", "db-pass", "a", "9LIVES",
		"_API_TOKEN", "spring.datasource.password", "web/KEY", "a b", "ünïcode", "",
		"x-plain", "x-", "x", "x_", "X-UPPER",
		// Look-alikes of encodings of the names above.
		"x-__API__TOKEN", "x-spring_2Edatasource_2Epassword", "x-web_2FKEY",
	}

	seen := map[string]string{}
	for _, name := range names {
		seg := secret.PathSegment(name)
		require.NoError(t, cluster.ValidatePath("shop/"+seg), "name %q encodes to %q", name, seg)
		if prev, ok := seen[seg]; ok {
			t.Fatalf("%q and %q both encode to %q", prev, name, seg)
		}
		seen[seg] = name
		assert.Equal(t, name, secret.SegmentName(seg), "decoding %q", seg)
	}
}

func TestPathSegmentLeavesValidNamesAlone(t *testing.T) {
	assert.Equal(t, "DATABASE_URL", secret.PathSegment("DATABASE_URL"))
	assert.Equal(t, "x-__API__TOKEN", secret.PathSegment("_API_TOKEN"))
	assert.Equal(t, "x-spring_2Edatasource_2Epassword", secret.PathSegment("spring.datasource.password"))
	assert.Equal(t, "x-x-plain", secret.PathSegment("x-plain"))
}

// A slash in a key used to make an app-wide var's path look like a service's.
func TestSealPathKeepsASlashedKeyOffAServicePath(t *testing.T) {
	assert.NotEqual(t, secret.SealPath("shop", "web", "KEY"), secret.SealPath("shop", "", "web/KEY"))
	assert.NotEqual(t, secret.TaskSealPath("shop", "migrate", "KEY"), secret.SealPath("shop", "tasks", "migrate/KEY"))
}
