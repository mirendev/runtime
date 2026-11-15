package cloudcli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"miren.dev/mflags"
)

// testdata/spec.json is a copy of what mirendev/cloud serves for the
// clusters service. The engine is tested against the real shape, but
// runtime never imports cloud: a copy is the whole coupling.

type call struct {
	method, path, contentType string
	query                     url.Values
	body                      map[string]any
}

type fakeBackend struct {
	calls     []call
	responses map[string]string // "METHOD path" -> body
	status    int
	resolved  map[string]string
}

func (f *fakeBackend) Do(_ context.Context, method, path string, query url.Values, contentType string, body []byte) (int, []byte, error) {
	c := call{method: method, path: path, query: query, contentType: contentType}
	if body != nil {
		if err := json.Unmarshal(body, &c.body); err != nil {
			return 0, nil, err
		}
	}
	f.calls = append(f.calls, c)
	status := f.status
	if status == 0 {
		status = 200
	}
	return status, []byte(f.responses[method+" "+path]), nil
}

func (f *fakeBackend) Resolve(_ context.Context, kind, value string) (string, error) {
	if id, ok := f.resolved[kind+":"+value]; ok {
		return id, nil
	}
	return value, nil
}

const selkie = `{"id":"cluster-tcdxtnk3czkg","name":"selkie","description":"","organization_id":"org-1","tags":{"env":"prod"},"miren_anywhere_mode":"auto","dns_hostname":"cluster-tcdxtnk3czkg.miren.systems","version":"v0.15.0","created_at":"2026-11-01T00:00:00Z","updated_at":"2026-11-01T00:00:00Z"}`

func setup(t *testing.T, backend *fakeBackend) (*mflags.Dispatcher, *bytes.Buffer) {
	t.Helper()
	data, err := os.ReadFile("testdata/spec.json")
	require.NoError(t, err)
	return setupSpec(t, backend, data)
}

func setupSpec(t *testing.T, backend *fakeBackend, data []byte) (*mflags.Dispatcher, *bytes.Buffer) {
	t.Helper()
	spec, err := ParseSpec(data)
	require.NoError(t, err)
	out := &bytes.Buffer{}
	e := &Engine{
		Spec:    spec,
		Out:     out,
		Connect: func(context.Context, string) (Backend, error) { return backend, nil },
		Confirm: func(string) (bool, error) { return false, nil },
	}
	d := mflags.NewDispatcher("miren")
	e.Register(d, "cloud api")
	return d, out
}

// Flags are the request schema's leaves, and only the ones given are sent:
// with a PATCH, that is the merge patch. No read first, no defaults.
func TestUpdateSendsOnlyGivenFlags(t *testing.T) {
	b := &fakeBackend{
		resolved:  map[string]string{"cluster:selkie": "cluster-tcdxtnk3czkg"},
		responses: map[string]string{"PATCH /api/v2/clusters/cluster-tcdxtnk3czkg": selkie},
	}
	d, out := setup(t, b)

	err := d.Execute([]string{"cloud", "api", "cluster", "update", "selkie", "--description", "the one in the closet", "--miren-anywhere-mode", "auto"})
	require.NoError(t, err)

	require.Len(t, b.calls, 1, "a merge patch needs no read")
	patch := b.calls[0]
	require.Equal(t, "PATCH", patch.method)
	require.Equal(t, "/api/v2/clusters/cluster-tcdxtnk3czkg", patch.path)
	require.Equal(t, "application/merge-patch+json", patch.contentType)
	require.Equal(t, map[string]any{
		"description":         "the one in the closet",
		"miren_anywhere_mode": "auto",
	}, patch.body)
	require.Contains(t, out.String(), "tags.env")
}

// Objects in the body nest as dotted flags, and a flag sets only its own
// leaf. Clusters have no nested patch, so this uses a small spec of its own.
func TestNestedFieldsAreDottedFlags(t *testing.T) {
	const nested = `{"x-miren-conventions": 1, "paths": {"/clusters/{cluster-id}/upgrade-policy": {"patch": {
		"operationId": "upgrade-policy.update",
		"requestBody": {"content": {"application/merge-patch+json": {"schema": {"$ref": "#/components/schemas/Patch"}}}}}}},
	"components": {"schemas": {
		"Patch": {"type": "object", "properties": {"enabled": {"type": "boolean"}, "window": {"$ref": "#/components/schemas/Window"}}},
		"Window": {"type": "object", "properties": {"start": {"type": "string", "example": "02:00"}, "days": {"type": "array", "items": {"type": "string", "enum": ["sun", "mon"]}}}}}}}`
	b := &fakeBackend{}
	d, _ := setupSpec(t, b, []byte(nested))
	require.NoError(t, d.Execute(strings.Fields("cloud api upgrade-policy update cluster-x --window.start 02:00 --window.days sun,mon --enabled=false")))
	require.Equal(t, map[string]any{
		"enabled": false,
		"window":  map[string]any{"start": "02:00", "days": []any{"sun", "mon"}},
	}, b.calls[0].body, "explicit false is sent; siblings left out stay out")
}

func TestFlagsComeFromTheSchema(t *testing.T) {
	data, err := os.ReadFile("testdata/spec.json")
	require.NoError(t, err)
	spec, err := ParseSpec(data)
	require.NoError(t, err)
	op, ok := spec.Find("cluster.update")
	require.True(t, ok)
	require.Equal(t, []Arg{{Param: "cluster-id", Resolve: "cluster", Doc: op.Args[0].Doc}}, op.Args, "{cluster-id} resolves by convention")
	byName := map[string]Flag{}
	for _, f := range op.Flags {
		byName[f.Name] = f
	}
	require.Equal(t, []string{"default", "never", "auto", "always"}, byName["miren-anywhere-mode"].Enum)
	require.Equal(t, "string", byName["name"].Type)

	list, ok := spec.Find("cluster.list")
	require.True(t, ok)
	require.Equal(t, "organization", list.Args[0].Resolve, "{org-id} resolves by convention")
	require.Equal(t, []string{"id", "name", "miren_anywhere_mode"}, list.Columns, "id, name, then the enums")
}

func TestListRendersATable(t *testing.T) {
	b := &fakeBackend{
		resolved:  map[string]string{"organization:friendconf": "org-1"},
		responses: map[string]string{"GET /api/v2/organizations/org-1/clusters": `{"items":[` + selkie + `]}`},
	}
	d, out := setup(t, b)
	require.NoError(t, d.Execute(strings.Fields("cloud api cluster list friendconf")))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 2)
	require.Equal(t, []string{"ID", "NAME", "MIREN_ANYWHERE_MODE"}, strings.Fields(lines[0]))
	require.Equal(t, []string{"cluster-tcdxtnk3czkg", "selkie", "auto"}, strings.Fields(lines[1]))
}

func TestGetRendersKeyValues(t *testing.T) {
	b := &fakeBackend{responses: map[string]string{"GET /api/v2/clusters/cluster-x": selkie}}
	d, out := setup(t, b)
	require.NoError(t, d.Execute(strings.Fields("cloud api cluster get cluster-x")))
	lines := map[string]string{}
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		k, v, _ := strings.Cut(l, " ")
		lines[k] = strings.TrimSpace(v)
	}
	require.Equal(t, "selkie", lines["name"])
	require.Equal(t, "prod", lines["tags.env"])

	out.Reset()
	require.NoError(t, d.Execute(strings.Fields("cloud api cluster get cluster-x --json")))
	require.True(t, json.Valid(out.Bytes()))
}

func TestDeleteAsksFirst(t *testing.T) {
	b := &fakeBackend{}
	d, _ := setup(t, b)
	err := d.Execute(strings.Fields("cloud api cluster delete cluster-x"))
	require.EqualError(t, err, "cancelled")
	require.Empty(t, b.calls, "declined, so nothing is sent")

	b.status = 204
	require.NoError(t, d.Execute(strings.Fields("cloud api cluster delete cluster-x --yes")))
	require.Equal(t, "DELETE", b.calls[0].method)
}

func TestErrorIsProblemDetails(t *testing.T) {
	b := &fakeBackend{status: 403, responses: map[string]string{
		"PATCH /api/v2/clusters/cluster-x": `{"type":"tag:miren.dev,2026:problem:forbidden","title":"Forbidden","status":403,"detail":"Only organization admins can update clusters"}`,
	}}
	d, _ := setup(t, b)
	err := d.Execute(strings.Fields("cloud api cluster update cluster-x --description hi"))
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, "tag:miren.dev,2026:problem:forbidden", apiErr.Type)
	require.Equal(t, "Only organization admins can update clusters", err.Error(), "the detail is what people read")
}

func TestErrorThatIsNotProblemDetails(t *testing.T) {
	b := &fakeBackend{status: 502, responses: map[string]string{
		"GET /api/v2/clusters/cluster-x": "Bad Gateway\n",
	}}
	d, _ := setup(t, b)
	err := d.Execute(strings.Fields("cloud api cluster get cluster-x"))
	require.EqualError(t, err, "Bad Gateway")
}

func TestNewerConventionsAskForUpgrade(t *testing.T) {
	_, err := ParseSpec([]byte(`{"x-miren-conventions": 2, "paths": {}}`))
	var up *UpgradeError
	require.ErrorAs(t, err, &up)
	require.Contains(t, err.Error(), "upgrade the CLI")
}
