package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func designConfig(endpoint, description string) string {
	return providerBlock(endpoint) + fmt.Sprintf(`
data "wsoft_group" "wsoft" {
  path = "g/wsoft"
}

resource "wsoft_group" "design" {
  name        = "design"
  description = %q
  parent_id   = data.wsoft_group.wsoft.id
}

resource "wsoft_group_member" "design_dave" {
  group_id           = wsoft_group.design.id
  wsoft_account_name = "dave"
  role               = "member"
}
`, description)
}

// The README example: a group under the token's group, with a member.
func TestGroup_SubgroupWithMember(t *testing.T) {
	f, srv := newFakeAccount(t)
	res := "wsoft_group.design"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		CheckDestroy: func(*terraform.State) error {
			for id, g := range f.groups {
				if g.name == "design" {
					return fmt.Errorf("design (%s) is left", id)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: designConfig(srv.URL, "Design"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.wsoft_group.wsoft", "id", teamID),
					resource.TestCheckNoResourceAttr("data.wsoft_group.wsoft", "parent_id"),
					resource.TestCheckResourceAttr(res, "path", "wsoft/design"),
					resource.TestCheckResourceAttr(res, "parent_id", teamID),
					resource.TestCheckResourceAttrPair("wsoft_group_member.design_dave", "group_id", res, "id"),
					func(s *terraform.State) error {
						id := s.RootModule().Resources[res].Primary.ID
						if f.members[id]["dave"] == nil {
							return fmt.Errorf("dave is not in design on the server")
						}
						return nil
					},
				),
			},
			{
				// The description changes in place.
				Config: designConfig(srv.URL, "Design club"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(res, "description", "Design club"),
			},
			{ResourceName: res, ImportState: true, ImportStateId: "g/wsoft/design", ImportStateVerify: true},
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
				ExpectError: regexp.MustCompile(`Cannot create a top-level group`),
			},
			{
				Config:      providerBlock(srv.URL) + "resource \"wsoft_group\" \"x\" {\n  name      = \"x\"\n  parent_id = \"" + otherID + "\"\n}\n",
				ExpectError: regexp.MustCompile("グループが見つかりません"),
			},
		},
	})
}

// Dropping parent_id from a managed subgroup must stop at plan time instead of
// deleting the group and then failing to create a top-level one.
func TestGroup_RemovingParentStopsAtPlan(t *testing.T) {
	f, srv := newFakeAccount(t)
	sub := providerBlock(srv.URL) + "resource \"wsoft_group\" \"g\" {\n  name = \"design\"\n  parent_id = \"" + teamID + "\"\n}\n"
	top := providerBlock(srv.URL) + "resource \"wsoft_group\" \"g\" {\n  name = \"design\"\n}\n"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{Config: sub},
			{
				Config:      top,
				ExpectError: regexp.MustCompile(`Cannot create a top-level group`),
				Check: func(*terraform.State) error {
					for _, g := range f.groups {
						if g.name == "design" {
							return nil
						}
					}
					return fmt.Errorf("design was deleted")
				},
			},
			{Config: sub, PlanOnly: true},
		},
	})
}

// The token group is recorded on every successful access, so after switching
// to a parent group's token, a group deleted outside Terraform is detected.
func TestGroup_DeletedAfterTokenSwitch(t *testing.T) {
	f, srv := newFakeAccount(t)
	const designID = "44444444-4444-4444-8444-444444444444"
	f.groups[designID] = &fakeGroup{name: "design", parent: teamID}
	docs := func(description string) string {
		return providerBlock(srv.URL) + fmt.Sprintf("resource \"wsoft_group\" \"docs\" {\n  name        = \"docs\"\n  description = %q\n  parent_id   = %q\n}\n", description, designID)
	}
	switchTo := func(group string) { f.mu.Lock(); f.group = group; f.mu.Unlock() }
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders,
		Steps: []resource.TestStep{
			{PreConfig: func() { switchTo(designID) }, Config: docs("Docs")},
			{PreConfig: func() { switchTo(teamID) }, Config: docs("Docs team")},
			{
				PreConfig: func() {
					f.mu.Lock()
					defer f.mu.Unlock()
					for id, g := range f.groups {
						if g.name == "docs" {
							delete(f.groups, id)
						}
					}
				},
				Config:             docs("Docs team"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}
