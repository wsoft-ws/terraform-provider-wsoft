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
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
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

// knownScopes are the scopes an access token may hold.
var knownScopes = []string{
	scopeRead, scopeWrite,
	"wsoft:group:read", "wsoft:group:write",
	"wsoft:group:members:read", "wsoft:group:members:write", "wsoft:group:members:admin",
}

// apiClient calls the WSOFT account API with an access token obtained from
// a personal access token via the client_credentials grant.
type apiClient struct {
	endpoint string
	http     *http.Client
	ua       string

	groupOnce sync.Once
	group     string
	groupErr  error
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
		AuthStyle:    oauth2.AuthStyleInHeader,
	}
	// The token source outlives the Configure call, so it must not use its context.
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Timeout: httpTimeout})
	// The token endpoint grants only the scopes asked for and refuses the
	// whole request if one is not the token's, so probe each one.
	// ponytail: one request per known scope on every run; ask the account
	// service for the token's scopes instead if the list grows long.
	granted := []string{}
	for _, sc := range knownScopes {
		probe := cfg
		probe.Scopes = []string{sc}
		_, err := probe.Token(ctx)
		var re *oauth2.RetrieveError
		switch {
		case err == nil:
			granted = append(granted, sc)
		case !errors.As(err, &re) || re.ErrorCode != "invalid_scope":
			return nil, fmt.Errorf("exchange token: %w", err)
		}
	}
	if len(granted) == 0 {
		return nil, errors.New("the access token holds none of the scopes this provider uses")
	}
	cfg.Scopes = granted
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
	if resp.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &e)
		err := fmt.Errorf("%s %s: %d", method, path, resp.StatusCode)
		if resp.StatusCode == http.StatusNotFound {
			err = fmt.Errorf("%w: %s %s", errNotFound, method, path)
		}
		if e.Message != "" {
			err = fmt.Errorf("%w: %s", err, e.Message)
		}
		return err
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

type groupMember struct {
	UserID           string `json:"user_id"`
	WsoftAccountName string `json:"wsoft_account_name"`
	Role             string `json:"role"`
}

// tokenGroup returns the group ID the access token targets, or "" for a
// personal token. Asked once per run.
func (c *apiClient) tokenGroup(ctx context.Context) (string, error) {
	c.groupOnce.Do(func() { c.group, c.groupErr = c.fetchTokenGroup(ctx) })
	return c.group, c.groupErr
}

func (c *apiClient) fetchTokenGroup(ctx context.Context) (string, error) {
	var out struct {
		Token struct {
			ResourceOwner string `json:"resource_owner"`
		} `json:"token"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/token", nil, &out); err != nil {
		return "", err
	}
	id, _ := strings.CutPrefix(out.Token.ResourceOwner, "g/")
	if id == out.Token.ResourceOwner {
		return "", nil
	}
	return id, nil
}

func groupPath(groupID, rest string) string {
	return "/api/groups/" + url.PathEscape(groupID) + rest
}

func (c *apiClient) listMembers(ctx context.Context, groupID string) ([]groupMember, error) {
	var out struct {
		Members []groupMember `json:"members"`
	}
	err := c.do(ctx, http.MethodGet, groupPath(groupID, "/members"), nil, &out)
	return out.Members, err
}

// memberChange calls POST/DELETE on /members or /admins for one user.
func (c *apiClient) memberChange(ctx context.Context, method, groupID, which, name string) error {
	return c.do(ctx, method, groupPath(groupID, "/"+which), map[string]string{"wsoft_account_name": name}, nil)
}

type group struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Path          string `json:"path"`
	Description   string `json:"description"`
	ParentGroupID string `json:"parent_group_id"`
}

func (c *apiClient) createGroup(ctx context.Context, name, description, parentID string) (*group, error) {
	var out group
	err := c.do(ctx, http.MethodPost, "/api/groups", map[string]string{"name": name, "description": description, "parent_group": parentID}, &out)
	return &out, err
}

func (c *apiClient) getGroup(ctx context.Context, id string) (*group, error) {
	var out group
	err := c.do(ctx, http.MethodGet, groupPath(id, ""), nil, &out)
	return &out, err
}

func (c *apiClient) updateGroup(ctx context.Context, id, description string) (*group, error) {
	var out group
	err := c.do(ctx, http.MethodPatch, groupPath(id, ""), map[string]string{"description": description}, &out)
	return &out, err
}

func (c *apiClient) deleteGroup(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, groupPath(id, ""), nil, nil)
}

// groupByPath finds a group the token can see by its path ("wsoft/design").
func (c *apiClient) groupByPath(ctx context.Context, path string) (*group, error) {
	var out struct {
		Groups []group `json:"groups"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/groups", nil, &out); err != nil {
		return nil, err
	}
	path = strings.Trim(strings.TrimPrefix(path, "g/"), "/")
	for _, g := range out.Groups {
		if g.Path == path {
			return &g, nil
		}
	}
	return nil, fmt.Errorf("%w: no group at path %q that this token can see", errNotFound, path)
}

// The account service answers 404 both for a group that is gone and for one
// the access token cannot reach. Groups never move, so with the same token
// group a 404 means gone. Resources record, in private state, the token group
// of their last successful access; a 404 never overwrites it.
const tokenGroupKey = "token_group"

type privateGetter interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

type privateSetter interface {
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

func (c *apiClient) rememberTokenGroup(ctx context.Context, p privateSetter) diag.Diagnostics {
	g, err := c.tokenGroup(ctx)
	if err != nil {
		var d diag.Diagnostics
		d.AddError("Cannot read the access token", err.Error())
		return d
	}
	b, _ := json.Marshal(g)
	return p.SetKey(ctx, tokenGroupKey, b)
}

// confirmGone returns nil when a 404 means the resource is gone, or an error
// when the token now is for another group than the one that managed it.
func (c *apiClient) confirmGone(ctx context.Context, p privateGetter) error {
	b, d := p.GetKey(ctx, tokenGroupKey)
	var stored string
	if d.HasError() || len(b) == 0 || json.Unmarshal(b, &stored) != nil {
		return nil
	}
	cur, err := c.tokenGroup(ctx)
	if err != nil {
		return err
	}
	if cur != stored {
		return fmt.Errorf("this was managed with an access token for group %s, but the token now is for group %q, which may not reach it. "+
			"Switch back to that token, or remove it from the state (terraform state rm) if it really is gone", stored, cur)
	}
	return nil
}
