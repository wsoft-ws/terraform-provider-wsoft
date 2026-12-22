package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	teamID  = "11111111-1111-4111-8111-111111111111" // the token's group, "wsoft"
	otherID = "22222222-2222-4222-8222-222222222222" // a top-level group out of the token's reach
)

type fakeGroup struct{ name, description, parent string }

type fakeMember struct{ id, name, role string }

// fakeUsers are the registered accounts; alice issued the test token.
var fakeUsers = map[string]string{"alice": "u-alice", "bob": "u-bob", "carol": "u-carol", "dave": "u-dave"}

func (f *fakeAccount) path(id string) string {
	g := f.groups[id]
	if g.parent == "" {
		return g.name
	}
	return f.path(g.parent) + "/" + g.name
}

// reaches mirrors the account service: a group token reaches its group and the groups under it.
func (f *fakeAccount) reaches(id string) bool {
	for ; id != ""; id = f.groups[id].parent {
		if f.groups[id] == nil {
			return false
		}
		if id == f.group {
			return true
		}
	}
	return false
}

func (f *fakeAccount) groupJSON(id string) map[string]string {
	g := f.groups[id]
	return map[string]string{"id": id, "name": g.name, "path": f.path(id), "description": g.description, "parent_group_id": g.parent}
}

func (f *fakeAccount) serveGroup(r *http.Request, scopes []string, write func(int, any)) {
	if r.URL.Path == "/api/token" {
		owner := "auth0|alice"
		if f.group != "" {
			owner = "g/" + f.group
		}
		write(200, map[string]any{"token": map[string]any{"resource_owner": owner, "scopes": scopes}})
		return
	}
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Parent      string `json:"parent_group"`
		Account     string `json:"wsoft_account_name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	rest := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/groups"), "/")
	id, sub, _ := strings.Cut(rest, "/")
	need := "wsoft:group:read"
	switch {
	case sub == "admins":
		need = "wsoft:group:members:admin"
	case sub != "" && r.Method != http.MethodGet:
		need = "wsoft:group:members:write"
	case sub != "":
		need = "wsoft:group:members:read"
	case r.Method != http.MethodGet:
		need = "wsoft:group:write"
	}
	if f.group == "" || !slices.Contains(scopes, need) {
		write(403, map[string]string{"message": "権限が不足しています。"})
		return
	}
	if id == "" {
		f.serveGroups(r.Method, body.Name, body.Description, body.Parent, write)
		return
	}
	if !f.reaches(id) {
		write(404, map[string]string{"message": "グループが見つかりません。"})
		return
	}
	if sub == "" {
		switch r.Method {
		case http.MethodGet:
			write(200, f.groupJSON(id))
		case http.MethodPatch:
			f.groups[id].description = body.Description
			write(200, f.groupJSON(id))
		case http.MethodDelete:
			for _, g := range f.groups {
				if g.parent == id {
					write(409, map[string]string{"message": "子グループがあるため削除できません。"})
					return
				}
			}
			if id == f.group {
				write(409, map[string]string{"message": "トークンの対象のグループは、そのトークンでは削除できません。"})
				return
			}
			delete(f.groups, id)
			delete(f.members, id)
			write(204, nil)
		}
		return
	}
	f.serveMembers(r.Method, id, sub, body.Account, write)
}

func (f *fakeAccount) serveGroups(method, name, description, parent string, write func(int, any)) {
	if method == http.MethodGet {
		out := []map[string]string{}
		for id := range f.groups {
			if f.reaches(id) {
				out = append(out, f.groupJSON(id))
			}
		}
		write(200, map[string]any{"groups": out})
		return
	}
	switch {
	case parent == "":
		write(403, map[string]string{"message": "グループのトークンでは、そのグループの下にしかグループを作れません。"})
	case !f.reaches(parent):
		write(404, map[string]string{"message": "グループが見つかりません。"})
	default:
		f.next++
		id := fmt.Sprintf("33333333-3333-4333-8333-%012d", f.next)
		f.groups[id] = &fakeGroup{name, description, parent}
		// The creator becomes the new group's admin.
		f.members[id] = map[string]*fakeMember{"alice": {"u-alice", "alice", "admin"}}
		write(201, f.groupJSON(id))
	}
}

func (f *fakeAccount) serveMembers(method, groupID, which, account string, write func(int, any)) {
	members := f.members[groupID]
	if members == nil {
		members = map[string]*fakeMember{}
		f.members[groupID] = members
	}
	if method == http.MethodGet {
		out := []map[string]string{}
		for _, m := range members {
			out = append(out, map[string]string{"user_id": m.id, "wsoft_account_name": m.name, "role": m.role})
		}
		write(200, map[string]any{"members": out})
		return
	}
	key := strings.ToLower(account)
	uid, known := fakeUsers[key]
	m := members[key]
	switch {
	case method == http.MethodPost && !known:
		write(404, map[string]string{"message": "ユーザーが見つかりません。"})
	case method == http.MethodPost && which == "members":
		if m != nil && m.role == "admin" {
			write(409, map[string]string{"message": "このユーザーはグループの管理者です。"})
			return
		}
		members[key] = &fakeMember{uid, key, "member"}
		write(201, map[string]any{})
	case method == http.MethodPost && which == "admins":
		members[key] = &fakeMember{uid, key, "admin"}
		write(201, map[string]any{})
	case method == http.MethodDelete && which == "admins":
		if key == "alice" {
			write(409, map[string]string{"message": "トークンの発行者は管理者から外せません。"})
			return
		}
		if m != nil {
			m.role = "member"
		}
		write(204, nil)
	case method == http.MethodDelete && which == "members":
		if m != nil && m.role == "admin" {
			write(409, map[string]string{"message": "管理者はメンバーから外せません。"})
			return
		}
		delete(members, key)
		write(204, nil)
	default:
		write(405, map[string]string{"message": "method not allowed"})
	}
}

func memberConfig(endpoint, name, role string) string {
	roleLine := ""
	if role != "" {
		roleLine = fmt.Sprintf("  role = %q\n", role)
	}
	return providerBlock(endpoint) + fmt.Sprintf("resource \"wsoft_group_member\" \"m\" {\n  wsoft_account_name = %q\n%s}\n", name, roleLine)
}

func TestGroupMember_Lifecycle(t *testing.T) {
	f, srv := newFakeAccount(t)
	res := "wsoft_group_member.m"
	role := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if m := f.members[teamID]["bob"]; m == nil || m.role != want {
				return fmt.Errorf("server has bob = %+v, want role %s", m, want)
			}
			return nil
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		CheckDestroy: func(*terraform.State) error {
			if f.members[teamID]["bob"] != nil {
				return fmt.Errorf("bob is still a member")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				// The token's group is used, and the name keeps its spelling.
				Config: memberConfig(srv.URL, "Bob", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "group_id", teamID),
					resource.TestCheckResourceAttr(res, "wsoft_account_name", "Bob"),
					resource.TestCheckResourceAttr(res, "role", "member"),
					resource.TestCheckResourceAttr(res, "user_id", "u-bob"),
					resource.TestCheckResourceAttr(res, "id", teamID+"/u-bob"),
					role("member"),
				),
			},
			{Config: memberConfig(srv.URL, "Bob", "admin"), Check: role("admin")},
			{
				ResourceName:            res,
				ImportState:             true,
				ImportStateId:           "bob",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wsoft_account_name"}, // the import spells the name as given
			},
			// Destroying an admin demotes first; CheckDestroy confirms bob is gone.
		},
	})
}

func TestGroupMember_Errors(t *testing.T) {
	f, srv := newFakeAccount(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: memberConfig(srv.URL, "nobody", ""), ExpectError: regexp.MustCompile("ユーザーが見つかりません")},
			{Config: memberConfig(srv.URL, "carol", "owner"), ExpectError: regexp.MustCompile(`role must be "member" or "admin"`)},
		},
	})
	f.scopes = []string{"wsoft:group:members:read", "wsoft:group:members:write"}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: memberConfig(srv.URL, "carol", "admin"), ExpectError: regexp.MustCompile("権限が不足しています")},
		},
	})
	f.group = ""
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: memberConfig(srv.URL, "carol", ""), ExpectError: regexp.MustCompile("not for a group")},
		},
	})
}

// A typo in role is caught at plan time, before the old member is removed.
func TestGroupMember_InvalidRoleStopsAtPlan(t *testing.T) {
	f, srv := newFakeAccount(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: memberConfig(srv.URL, "bob", "")},
			{
				Config:      memberConfig(srv.URL, "carol", "memeber"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`role must be "member" or "admin"`),
			},
			{
				Config:   memberConfig(srv.URL, "bob", ""),
				PlanOnly: true,
				Check: func(*terraform.State) error {
					if f.members[teamID]["bob"] == nil {
						return fmt.Errorf("bob was removed")
					}
					return nil
				},
			},
		},
	})
}

// When the group is deleted outside Terraform, its memberships leave the state
// instead of failing every plan.
func TestGroupMember_GroupDeletedOutside(t *testing.T) {
	f, srv := newFakeAccount(t)
	cfg := providerBlock(srv.URL) + `
resource "wsoft_group" "g" {
  name      = "design"
  parent_id = "` + teamID + `"
}

resource "wsoft_group_member" "m" {
  group_id           = wsoft_group.g.id
  wsoft_account_name = "dave"
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					f.mu.Lock()
					defer f.mu.Unlock()
					for id, g := range f.groups {
						if g.name == "design" {
							delete(f.groups, id)
							delete(f.members, id)
						}
					}
				},
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// With a token for another group, a 404 cannot mean "gone": the plan stops and
// the state stays, so the membership is not silently forgotten.
func TestGroupMember_TokenForAnotherGroup(t *testing.T) {
	f, srv := newFakeAccount(t)
	cfg := providerBlock(srv.URL) + `
resource "wsoft_group" "g" {
  name      = "design"
  parent_id = "` + teamID + `"
}

resource "wsoft_group_member" "m" {
  group_id           = wsoft_group.g.id
  wsoft_account_name = "dave"
}
`
	switchTo := func(group string) func() {
		return func() { f.mu.Lock(); f.group = group; f.mu.Unlock() }
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig:   switchTo(otherID),
				Config:      cfg,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("managed with an access token for group"),
			},
			{
				// Back on the right token, nothing changed and nothing was lost.
				PreConfig: switchTo(teamID),
				Config:    cfg,
				PlanOnly:  true,
				Check: func(*terraform.State) error {
					for id, g := range f.groups {
						if g.name == "design" && f.members[id]["dave"] != nil {
							return nil
						}
					}
					return fmt.Errorf("dave was lost")
				},
			},
		},
	})
}
