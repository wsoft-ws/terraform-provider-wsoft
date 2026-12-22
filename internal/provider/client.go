package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

const (
	patPrefix   = "wsoft_pat_"
	scopeRead   = "wsoft:account:clients:read"
	scopeWrite  = "wsoft:account:clients:write"
	httpTimeout = 30 * time.Second
)

var errNotFound = errors.New("not found")

// apiClient calls the WSOFT account API with an access token obtained from
// a personal access token via the client_credentials grant.
type apiClient struct {
	endpoint string
	http     *http.Client
	ua       string
}

// splitPAT splits wsoft_pat_<client_id>_<secret>. client_id has no "_", so
// the secret is everything after the first "_".
func splitPAT(pat string) (clientID, secret string, err error) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(pat), patPrefix)
	if ok {
		clientID, secret, ok = strings.Cut(rest, "_")
	}
	if !ok || clientID == "" || secret == "" {
		return "", "", fmt.Errorf("token must look like %s<client_id>_<secret>", patPrefix)
	}
	return clientID, secret, nil
}

func newAPIClient(endpoint, pat, ua string) (*apiClient, error) {
	endpoint = strings.TrimRight(endpoint, "/")
	if u, err := url.Parse(endpoint); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("endpoint must be an absolute http(s) URL, got %q", endpoint)
	}
	clientID, secret, err := splitPAT(pat)
	if err != nil {
		return nil, err
	}
	cfg := clientcredentials.Config{
		ClientID:     clientID,
		ClientSecret: secret,
		TokenURL:     endpoint + "/oauth2/token",
		Scopes:       []string{scopeRead, scopeWrite},
		AuthStyle:    oauth2.AuthStyleInHeader,
	}
	// The token source outlives the Configure call, so it must not use its context.
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Timeout: httpTimeout})
	if _, err := cfg.Token(ctx); err != nil {
		var re *oauth2.RetrieveError
		if !errors.As(err, &re) || re.ErrorCode != "invalid_scope" {
			return nil, fmt.Errorf("exchange token: %w", err)
		}
		// A read-only token cannot ask for write.
		cfg.Scopes = []string{scopeRead}
		if _, err := cfg.Token(ctx); err != nil {
			return nil, fmt.Errorf("exchange token: %w", err)
		}
	}
	hc := cfg.Client(ctx)
	hc.Timeout = httpTimeout
	return &apiClient{endpoint: endpoint, http: hc, ua: ua}, nil
}

// do sends body as JSON (when non-nil) and decodes a JSON response into out
// (when non-nil). A 404 returns errNotFound.
func (c *apiClient) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.ua)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound {
		return errNotFound
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &e) == nil && e.Message != "" {
			return fmt.Errorf("%s %s: %d: %s", method, path, resp.StatusCode, e.Message)
		}
		return fmt.Errorf("%s %s: %d", method, path, resp.StatusCode)
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

func clientPath(id string) string { return "/api/oauth2/clients/" + url.PathEscape(id) }

func (c *apiClient) createClient(ctx context.Context, body map[string]any) (map[string]any, error) {
	var out struct {
		Client map[string]any `json:"client"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/oauth2/clients", body, &out); err != nil {
		return nil, err
	}
	return out.Client, nil
}

func (c *apiClient) getClient(ctx context.Context, id string) (map[string]any, error) {
	var out struct {
		Client map[string]any `json:"client"`
	}
	if err := c.do(ctx, http.MethodGet, clientPath(id), nil, &out); err != nil {
		return nil, err
	}
	return out.Client, nil
}

func (c *apiClient) updateClient(ctx context.Context, id string, body map[string]any) (map[string]any, error) {
	var out struct {
		Client map[string]any `json:"client"`
	}
	if err := c.do(ctx, http.MethodPut, clientPath(id), body, &out); err != nil {
		return nil, err
	}
	return out.Client, nil
}

func (c *apiClient) deleteClient(ctx context.Context, id string) error {
	err := c.do(ctx, http.MethodDelete, clientPath(id), nil, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return err
}
