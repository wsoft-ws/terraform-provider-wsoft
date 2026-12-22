package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func yakenConfig(endpoint, description string) string {
	return providerBlock(endpoint) + fmt.Sprintf(`
data "wsoft_group" "wsoft" {
  path = "g/wsoft"
}

resource "wsoft_group" "yaken" {
  name        = "yaken"
  description = %q
  parent_id   = data.wsoft_group.wsoft.id
}

resource "wsoft_group_member" "yaken_rokuosan" {
  group_id           = wsoft_group.yaken.id
  wsoft_account_name = "rokuosan"
  role               = "member"
}
`, description)
}

// The README example: a group under the token's group, with a member.
func TestGroup_SubgroupWithMember(t *testing.T) {
	f, srv := newFakeAccount(t)
	res := "wsoft_group.yaken"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		CheckDestroy: func(*terraform.State) error {
			for id, g := range f.groups {
				if g.name == "yaken" {
					return fmt.Errorf("yaken (%s) is left", id)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: yakenConfig(srv.URL, "Yaken"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.wsoft_group.wsoft", "id", teamID),
					resource.TestCheckNoResourceAttr("data.wsoft_group.wsoft", "parent_id"),
					resource.TestCheckResourceAttr(res, "path", "wsoft/yaken"),
					resource.TestCheckResourceAttr(res, "parent_id", teamID),
					resource.TestCheckResourceAttrPair("wsoft_group_member.yaken_rokuosan", "group_id", res, "id"),
					func(s *terraform.State) error {
						id := s.RootModule().Resources[res].Primary.ID
						if f.members[id]["rokuosan"] == nil {
							return fmt.Errorf("rokuosan is not in yaken on the server")
						}
						return nil
					},
				),
			},
			{
				// The description changes in place.
				Config: yakenConfig(srv.URL, "Yaken club"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(res, "description", "Yaken club"),
			},
			{ResourceName: res, ImportState: true, ImportStateId: "g/wsoft/yaken", ImportStateVerify: true},
		},
	})
}

// The token's own (top-level) group can be brought under Terraform by import.
func TestGroup_ImportTokenGroup(t *testing.T) {
	_, srv := newFakeAccount(t)
	group := `resource "wsoft_group" "wsoft" {
  name        = "wsoft"
  description = "WSOFT"
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config: providerBlock(srv.URL) + "import {\n  to = wsoft_group.wsoft\n  id = \"wsoft\"\n}\n" + group,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("wsoft_group.wsoft", plancheck.ResourceActionNoop)},
				},
			},
			// Stop managing it without deleting it (the token cannot delete its own group).
			{Config: providerBlock(srv.URL) + "removed {\n  from = wsoft_group.wsoft\n  lifecycle {\n    destroy = false\n  }\n}\n"},
		},
	})
}

func TestGroup_Errors(t *testing.T) {
	_, srv := newFakeAccount(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{
				Config:      providerBlock(srv.URL) + `resource "wsoft_group" "new" { name = "new" }`,
				ExpectError: regexp.MustCompile(`(?s)そのグループの下にしか.*terraform import`),
			},
			{
				Config:      providerBlock(srv.URL) + "resource \"wsoft_group\" \"x\" {\n  name      = \"x\"\n  parent_id = \"" + otherID + "\"\n}\n",
				ExpectError: regexp.MustCompile("グループが見つかりません"),
			},
		},
	})
}
