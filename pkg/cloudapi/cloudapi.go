// Package cloudapi talks to Miren Cloud's HTTP API on behalf of a logged-in
// user. It covers the endpoints the CLI needs to answer "what clusters do I
// have, and can cloud reach this one", and it owns the base URL, the bearer
// token, and the request and response decoding that go with them.
//
// Deciding which identity to use, what to render, and how to reach a cluster
// stays with the caller. This package only makes the calls.
package cloudapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"miren.dev/runtime/version"
)

const (
	// listTimeout bounds the cluster listing, which a person is usually
	// waiting on.
	listTimeout = 30 * time.Second

	// onlineTimeout is shorter because the answer is worth no more than no
	// answer: a caller that cannot find out treats the cluster as unreachable
	// either way, so waiting longer buys nothing.
	onlineTimeout = 10 * time.Second
)

// Cluster is a cluster as Miren Cloud describes it.
type Cluster struct {
	XID               string         `json:"xid"`
	Name              string         `json:"name"`
	Description       string         `json:"description,omitempty"`
	Tags              map[string]any `json:"tags"`
	APIAddresses      []string       `json:"api_addresses,omitempty"`
	CACertFingerprint string         `json:"ca_cert_fingerprint,omitempty"`
	OrganizationXID   string         `json:"organization_xid"`
	OrganizationName  string         `json:"organization_name"`
}

// HasReachableAddress reports whether cloud advertised at least one API address
// for this cluster. A cluster with none can't be dialed by any client, so it
// would otherwise be silently hidden from `miren cluster add`. The most common
// cause is a firewalled inbound port: miren connects over QUIC (UDP 8443), and
// when cloud's netcheck can't reach that port it drops the discovered public
// IP, leaving the cluster advertising nothing. See MIR-1316.
func (c Cluster) HasReachableAddress() bool {
	return len(c.APIAddresses) > 0
}

// TokenFunc returns a bearer token for the request about to be made. It is a
// function rather than a string because tokens expire, and the caller holds the
// machinery for refreshing and persisting them.
type TokenFunc func(ctx context.Context) (string, error)

// Client calls one Miren Cloud instance as one identity.
type Client struct {
	baseURL string
	token   TokenFunc
}

// New returns a client for the cloud at baseURL, authenticating with token.
func New(baseURL string, token TokenFunc) (*Client, error) {
	if baseURL == "" {
		return nil, fmt.Errorf("no cloud URL configured")
	}
	if token == nil {
		return nil, fmt.Errorf("no way to authenticate with %s", baseURL)
	}

	return &Client{baseURL: baseURL, token: token}, nil
}

// BaseURL is the cloud this client talks to. Callers use it to say which cloud
// they are talking about, and to notice an unencrypted one.
func (c *Client) BaseURL() string { return c.baseURL }

// ListClusters returns every cluster the account can see.
func (c *Client) ListClusters(ctx context.Context) ([]Cluster, error) {
	var response struct {
		Clusters []Cluster `json:"clusters"`
	}

	if err := c.get(ctx, listTimeout, &response, "/api/v1/users/clusters"); err != nil {
		return nil, err
	}

	return response.Clusters, nil
}

// ClusterOnline reports whether cloud currently holds a link to the cluster,
// which is the precondition for relaying calls to it.
//
// A cluster with no id cannot be asked about, and reports as not online rather
// than as an error: the caller reaches the same decision either way.
func (c *Client) ClusterOnline(ctx context.Context, clusterXID string) (bool, error) {
	if clusterXID == "" {
		return false, nil
	}

	var response struct {
		Online bool `json:"online"`
	}

	if err := c.get(ctx, onlineTimeout, &response, "/api/v1/clusters/", clusterXID, "/online"); err != nil {
		return false, err
	}

	return response.Online, nil
}

// VolumeLease is a volume lease cloud granted to a cluster on an admin's behalf.
type VolumeLease struct {
	LeaseID   string `json:"lease_id"`
	VolumeID  string `json:"volume_id"`
	Nonce     string `json:"nonce"`
	ClusterID string `json:"cluster_id"`
}

// TakeOverVolumeLease breaks a volume lease granted before `before`, fencing
// its writer, and grants a new one to the cluster's service account. Only an
// organization admin may; the caller hands the returned nonce to the cluster,
// which then writes under it with its own credentials.
func (c *Client) TakeOverVolumeLease(ctx context.Context, orgXID, volumeXID, clusterXID, acquisitionID string, before time.Time) (*VolumeLease, error) {
	endpoint, err := url.JoinPath(c.baseURL, "/api/v1/organizations", orgXID, "volumes", volumeXID, "lease/takeover")
	if err != nil {
		return nil, err
	}
	resp, err := c.request(ctx, listTimeout, http.MethodPost, endpoint, map[string]any{
		"acquisition_id": acquisitionID, "take_over_before": before, "cluster_id": clusterXID,
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var lease VolumeLease
	if err := json.NewDecoder(resp.Body).Decode(&lease); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}
	if lease.Nonce == "" || lease.VolumeID != volumeXID || lease.ClusterID != clusterXID {
		return nil, fmt.Errorf("cloud did not grant volume %s's lease to cluster %s", volumeXID, clusterXID)
	}
	return &lease, nil
}

func (c *Client) get(ctx context.Context, timeout time.Duration, out any, pathParts ...string) error {
	endpoint, err := url.JoinPath(c.baseURL, pathParts...)
	if err != nil {
		return err
	}

	resp, err := c.request(ctx, timeout, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}
	return nil
}

type responseError struct {
	status int
	body   string
}

func (e *responseError) Error() string {
	return fmt.Sprintf("cloud returned status %d: %s", e.status, e.body)
}

func (c *Client) request(ctx context.Context, timeout time.Duration, method, endpoint string, body any) (*http.Response, error) {
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return nil, err
		}
	}
	token, err := c.token(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to authenticate: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "miren/"+version.Version)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		// Bounded: the body here only ever goes into an error message, and a
		// proxy having a bad day can answer with something enormous. Reading
		// all of it would turn a failed request into a failed process.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, &responseError{status: resp.StatusCode, body: strings.TrimSpace(string(body))}
	}

	return resp, nil
}

// doTimeout bounds a generic call made on a person's behalf.
const doTimeout = 60 * time.Second

// Do sends one authenticated request and returns the status and body
// whatever the status is: callers read cloud's problem details themselves.
// path is absolute on the cloud (/api/v2/...).
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, contentType string, body []byte) (int, []byte, error) {
	endpoint := strings.TrimSuffix(c.baseURL, "/") + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	token, err := c.token(ctx)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to authenticate: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, doTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "miren/"+version.Version)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		if contentType == "" {
			contentType = "application/json"
		}
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	return resp.StatusCode, data, err
}

// FetchSpec fetches the cloud's /api/v2 spec. With etag set, an unchanged
// spec comes back as notModified and no body. The spec describes the API,
// not the caller, so this needs no token.
func FetchSpec(ctx context.Context, baseURL, etag string) (spec []byte, newETag string, notModified bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, onlineTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(baseURL, "/")+"/api/v2/spec", nil)
	if err != nil {
		return nil, "", false, err
	}
	req.Header.Set("User-Agent", "miren/"+version.Version)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil, etag, true, nil
	case http.StatusOK:
		data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		return data, resp.Header.Get("ETag"), false, err
	case http.StatusNotFound:
		return nil, "", false, fmt.Errorf("%s doesn't serve /api/v2 yet", baseURL)
	default:
		return nil, "", false, fmt.Errorf("fetch %s/api/v2/spec: status %d", baseURL, resp.StatusCode)
	}
}
