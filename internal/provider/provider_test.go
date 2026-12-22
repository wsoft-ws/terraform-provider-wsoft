package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// fakeAccount mimics the parts of the WSOFT account API the provider uses:
// Hydra's client_credentials token endpoint, /api/oauth2/clients, /api/token
// and the group member endpoints (see group_member_resource_test.go).
type fakeAccount struct {
	mu      sync.Mutex
	scopes  []string // the scopes the PAT holds
	clients map[string]map[string]any
	next    int
	group   string                            // the token's group ("" = personal token)
	groups  map[string]*fakeGroup             // by ID
	members map[string]map[string]*fakeMember // by group ID, then lower-case wsoft_account_name
}

const testPAT = "wsoft_pat_pat-client_s3cr_et"

func newFakeAccount(t *testing.T) (*fakeAccount, *httptest.Server) {
	f := &fakeAccount{
		scopes: knownScopes, clients: map[string]map[string]any{}, group: teamID,
		groups:  map[string]*fakeGroup{teamID: {name: "wsoft", description: "WSOFT"}, otherID: {name: "other"}},
		members: map[string]map[string]*fakeMember{teamID: {"alice": {"u-alice", "alice", "admin"}}},
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeAccount) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	write := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	if r.URL.Path == "/oauth2/token" {
		id, secret, ok := r.BasicAuth()
		_ = r.ParseForm()
		if !ok || id != "pat-client" || secret != "s3cr_et" || r.PostForm.Get("grant_type") != "client_credentials" {
			write(401, map[string]string{"error": "invalid_client"})
			return
		}
		scope := r.PostForm.Get("scope")
		for _, sc := range strings.Fields(scope) {
			if !slices.Contains(f.scopes, sc) {
				write(400, map[string]string{"error": "invalid_scope"})
				return
			}
		}
		write(200, map[string]any{"access_token": "at:" + scope, "token_type": "bearer", "expires_in": 3600})
		return
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer at:") {
		write(401, map[string]string{"message": "unauthorized"})
		return
	}
	if r.URL.Path == "/api/token" || r.URL.Path == "/api/groups" || strings.HasPrefix(r.URL.Path, "/api/groups/") {
		f.serveGroup(r, strings.Fields(strings.TrimPrefix(auth, "Bearer at:")), write)
		return
	}
	if r.Method != http.MethodGet && !strings.Contains(auth, scopeWrite) {
		write(403, map[string]string{"message": "権限が不足しています。"})
		return
	}
	id, _ := strings.CutPrefix(r.URL.Path, "/api/oauth2/clients/")
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/oauth2/clients":
		f.next++
		id := fmt.Sprintf("client-%d", f.next)
		meta, _ := body["metadata"].(map[string]any)
		if meta == nil {
			meta = map[string]any{}
		}
		owner, _ := body["owner"].(string)
		if owner == "" {
			owner = "g/team"
		}
		meta["owner"] = owner
		if meta["visibility"] == nil {
			meta["visibility"] = "private"
		}
		c := map[string]any{
			"client_id": id, "client_name": body["client_name"], "metadata": meta,
			"scope": "openid offline_access email profile", "grant_types": []any{"authorization_code", "refresh_token"},
			"response_types": []any{"code"}, "token_endpoint_auth_method": "client_secret_basic",
			"redirect_uris": nil, "post_logout_redirect_uris": nil, "contacts": nil, "client_uri": "",
		}
		for k, v := range body {
			if k != "metadata" && k != "owner" {
				c[k] = v
			}
		}
		f.clients[id] = c
		out := map[string]any{}
		for k, v := range c {
			out[k] = v
		}
		out["client_secret"] = "generated-secret"
		write(201, map[string]any{"client": out})
	case f.clients[id] == nil:
		write(404, map[string]string{"message": "クライアントが見つかりません。"})
	case r.Method == http.MethodGet:
		write(200, map[string]any{"client": f.clients[id]})
	case r.Method == http.MethodPut:
		c := f.clients[id]
		for k, v := range body {
			switch {
			case k == "metadata":
				meta := c["metadata"].(map[string]any)
				for mk, mv := range v.(map[string]any) {
					meta[mk] = mv
				}
			case v == nil && (k == "redirect_uris" || k == "post_logout_redirect_uris" || k == "contacts"):
				c[k] = []any{}
			case v == nil:
				c[k] = ""
			default:
				c[k] = v
			}
		}
		write(200, map[string]any{"client": c})
	case r.Method == http.MethodDelete:
		delete(f.clients, id)
		w.WriteHeader(204)
	default:
		write(405, map[string]string{"message": "method not allowed"})
	}
}

var testProviders = map[string]func() (tfprotov6.ProviderServer, error){
	"wsoft": providerserver.NewProtocol6WithError(New("test")()),
}

func providerBlock(endpoint string) string {
	return fmt.Sprintf("provider \"wsoft\" {\n  endpoint = %q\n  token = %q\n}\n", endpoint, testPAT)
}

func TestOAuth2Client_Lifecycle(t *testing.T) {
	f, srv := newFakeAccount(t)
	res := "wsoft_oauth2_client.app"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		CheckDestroy: func(*terraform.State) error {
			if len(f.clients) != 0 {
				return fmt.Errorf("clients left: %v", f.clients)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: providerBlock(srv.URL) + `
resource "wsoft_oauth2_client" "app" {
  client_name   = "My App"
  redirect_uris = ["https://example.com/callback"]
}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "id", "client-1"),
					resource.TestCheckResourceAttr(res, "owner", "g/team"),
					resource.TestCheckResourceAttr(res, "visibility", "private"),
					resource.TestCheckResourceAttr(res, "client_secret", "generated-secret"),
					resource.TestCheckResourceAttr(res, "scope", "openid offline_access email profile"),
					resource.TestCheckResourceAttr(res, "redirect_uris.0", "https://example.com/callback"),
					resource.TestCheckResourceAttr(res, "client_uri", ""),
					resource.TestCheckResourceAttr(res, "contacts.#", "0"),
				),
			},
			{
				// Rename and drop redirect_uris: the API must be told to clear them.
				Config: providerBlock(srv.URL) + `
resource "wsoft_oauth2_client" "app" {
  client_name = "Renamed"
  scope       = "openid profile"
  client_uri  = "https://example.com"
}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "id", "client-1"),
					resource.TestCheckResourceAttr(res, "client_name", "Renamed"),
					resource.TestCheckResourceAttr(res, "client_secret", "generated-secret"),
					resource.TestCheckResourceAttr(res, "redirect_uris.#", "0"),
					func(*terraform.State) error {
						if n := len(f.clients["client-1"]["redirect_uris"].([]any)); n != 0 {
							return fmt.Errorf("server still has %d redirect_uris", n)
						}
						return nil
					},
				),
			},
			{
				ResourceName:            res,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"client_secret"},
			},
		},
	})
}

func TestOAuth2Client_DeletedOutsideTerraform(t *testing.T) {
	f, srv := newFakeAccount(t)
	cfg := providerBlock(srv.URL) + `resource "wsoft_oauth2_client" "app" { client_name = "x" }`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig:          func() { f.mu.Lock(); delete(f.clients, "client-1"); f.mu.Unlock() },
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestReadOnlyTokenCanReadButNotWrite(t *testing.T) {
	f, srv := newFakeAccount(t)
	f.scopes = []string{scopeRead}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{{
			Config:      providerBlock(srv.URL) + `resource "wsoft_oauth2_client" "app" { client_name = "x" }`,
			ExpectError: regexp.MustCompile("権限が不足しています"),
		}},
	})
}

func TestSplitPAT(t *testing.T) {
	id, secret, err := splitPAT(" wsoft_pat_abc-123_se_cr_et ")
	if err != nil || id != "abc-123" || secret != "se_cr_et" {
		t.Fatalf("got %q %q %v", id, secret, err)
	}
	for _, bad := range []string{"", "abc_def", "wsoft_pat_", "wsoft_pat_abc", "wsoft_pat_abc_", "wsoft_pat__x"} {
		if _, _, err := splitPAT(bad); err == nil {
			t.Errorf("splitPAT(%q) accepted", bad)
		}
	}
}

// Importing an existing client must plan no change, whether the config leaves
// optional fields out or writes them as empty values.
func TestOAuth2Client_ImportPlansNoChange(t *testing.T) {
	for name, fields := range map[string]string{
		"omitted": "",
		"empty":   "redirect_uris = []\n  contacts = []\n  client_uri = \"\"",
	} {
		t.Run(name, func(t *testing.T) {
			f, srv := newFakeAccount(t)
			f.clients["existing"] = map[string]any{
				"client_id": "existing", "client_name": "Existing",
				"metadata": map[string]any{"owner": "g/team", "visibility": "private"},
				"scope":    "openid", "grant_types": []any{"authorization_code"}, "response_types": []any{"code"},
				"token_endpoint_auth_method": "client_secret_basic",
				"redirect_uris":              nil, "contacts": []any{}, "client_uri": "",
			}
			cfg := providerBlock(srv.URL) + `
import {
  to = wsoft_oauth2_client.app
  id = "existing"
}

resource "wsoft_oauth2_client" "app" {
  client_name = "Existing"
  ` + fields + `
}`
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviders,
				Steps: []resource.TestStep{{
					Config: cfg,
					ConfigPlanChecks: resource.ConfigPlanChecks{
						PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("wsoft_oauth2_client.app", plancheck.ResourceActionNoop)},
					},
				}},
			})
		})
	}
}
