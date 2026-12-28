// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package environment_group_rule_set_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/cloud"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/config"
	"github.com/microsoft/terraform-provider-power-platform/internal/constants"
	"github.com/microsoft/terraform-provider-power-platform/internal/helpers"
	"github.com/microsoft/terraform-provider-power-platform/internal/mocks"
)

const groupID = "00000000-0000-0000-0000-000000000001"

func TestUnitEnvironmentGroupRuleResource_InvalidInputs(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{{Config: `
 resource "powerplatform_environment_group_rule" "example" {
 environment_group_id = "` + groupID + `"
 rule_id = "FutureRule"
 inputs = "[]"
 }`, ExpectError: regexp.MustCompile("JSON object")}},
	})
}

const (
	groupAddress  = "powerplatform_environment_group.test"
	firstAddress  = "powerplatform_environment_group_rule.first"
	secondAddress = "powerplatform_environment_group_rule.second"
	firstRule     = "CanvasAppsCodeComponents"
	secondRule    = "CodeAppsFeature"
)

func TestUnitEnvironmentGroupRuleResource_Coexistence(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	mocks.ActivateEnvironmentHttpMocks()
	mockRuleBasedPolicy()
	httpmock.RegisterRegexpResponder("GET", regexp.MustCompile(`/governance/environmentGroups/[^/]+/ruleSets`), httpmock.NewStringResponder(http.StatusNoContent, ""))
	const typed = `
resource "powerplatform_environment_group_rule_set" "typed" {
 environment_group_id = "` + groupID + `"
 rules = {
   advanced_connector_policies_only = { enabled = true }
 }
}
`
	const individual = `
resource "powerplatform_environment_group_rule" "first" {
 environment_group_id = "` + groupID + `"
 rule_id = "FutureRule"
 inputs = <<-JSON
 { "enabled": false, "count": 3 }
 JSON
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: typed},
			{Config: typed + individual, Check: resource.TestCheckResourceAttr(firstAddress, "id", groupID+"/FutureRule")},
			{Config: individual, Check: resource.TestCheckResourceAttr(firstAddress, "policy_id", mockPolicyId)},
			{Config: individual, PlanOnly: true},
			{ResourceName: firstAddress, ImportState: true, ImportStateId: groupID + "/FutureRule", ImportStateVerify: true, ImportStateVerifyIgnore: []string{"inputs"}},
		},
	})
}

func TestAccEnvironmentGroupRuleResource_Lifecycle(t *testing.T) {
	name := "tf1360-" + uuid.NewString()
	group := fmt.Sprintf(`
resource "powerplatform_environment_group" "test" {
 display_name = %q
 description = "Disposable environment group rule acceptance test"
}
`, name)
	first := func(enabled bool) string {
		return fmt.Sprintf(`
resource "powerplatform_environment_group_rule" "first" {
 environment_group_id = powerplatform_environment_group.test.id
 rule_id = "CanvasAppsCodeComponents"
 inputs = jsonencode({IsCustomControlsInCanvasAppsEnabled = %t})
}
`, enabled)
	}
	second := `
resource "powerplatform_environment_group_rule" "second" {
 environment_group_id = powerplatform_environment_group.test.id
 rule_id = "CodeAppsFeature"
 inputs = jsonencode({PowerApps_AllowCodeApps = false})
}
`
	canvasOff := expectedRule{firstAddress, firstRule, "IsCustomControlsInCanvasAppsEnabled", false}
	canvasOn := canvasOff
	canvasOn.enabled = true
	codeAppsOff := expectedRule{secondAddress, secondRule, "PowerApps_AllowCodeApps", false}
	fixture := ruleFixture{name: name}
	both := group + first(true) + second
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestAccProtoV6ProviderFactories,
		PreCheck:                 func() { fixture.client = ruleCheckClient(t) },
		CheckDestroy:             fixture.destroyed,
		Steps: []resource.TestStep{
			{Config: group, Check: fixture.empty},
			{Config: group + first(false), Check: fixture.rules(canvasOff)},
			{Config: group + first(false) + second, Check: fixture.rules(canvasOff, codeAppsOff)},
			{Config: both, Check: fixture.rules(canvasOn, codeAppsOff)},
			{Config: both, PlanOnly: true},
			{ResourceName: firstAddress, ImportState: true, ImportStateVerify: true},
			{Config: group + second, Check: fixture.rules(codeAppsOff)},
			{Config: group, Check: fixture.empty},
		},
	})
}

// Read independently of Terraform state, including after the last destroy.
type ruleFixture struct {
	client              *api.Client
	name, group, policy string
}

func ruleCheckClient(t *testing.T) *api.Client {
	t.Helper()
	cfg := &config.ProviderConfig{
		TenantId:     os.Getenv(constants.ENV_VAR_POWER_PLATFORM_TENANT_ID),
		ClientId:     os.Getenv(constants.ENV_VAR_POWER_PLATFORM_CLIENT_ID),
		ClientSecret: os.Getenv(constants.ENV_VAR_POWER_PLATFORM_CLIENT_SECRET),
		Cloud:        cloud.AzurePublic,
		Urls:         config.ProviderConfigUrls{BapiUrl: constants.PUBLIC_BAPI_DOMAIN, PowerAppsScope: constants.PUBLIC_POWERAPPS_SCOPE, PowerPlatformUrl: constants.PUBLIC_POWERPLATFORM_API_DOMAIN, PowerPlatformScope: constants.PUBLIC_POWERPLATFORM_API_SCOPE},
	}
	if !cfg.IsClientSecretCredentialsProvided() {
		t.Fatal("This acceptance test requires Power Platform service principal credentials")
	}
	return api.NewApiClientBase(cfg, api.NewAuthBase(cfg))
}

const (
	policiesURL = "https://api.powerplatform.com/governance/ruleBasedPolicies/"
	bapURL      = "https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/"
	policyQuery = "?api-version=2024-10-01"
	groupQuery  = "?api-version=2021-04-01"
)

func (f *ruleFixture) get(endpoint string, status int, result any) error {
	_, err := f.client.Execute(context.Background(), nil, http.MethodGet, endpoint, nil, nil, []int{status}, result)
	return err
}

func (f *ruleFixture) empty(s *terraform.State) error {
	id := s.RootModule().Resources[groupAddress].Primary.ID
	if f.group != "" && f.group != id {
		return errors.New("group was replaced")
	}
	f.group = id
	var info struct{ DisplayName string }
	if err := f.get(bapURL+"environmentGroups/"+id+groupQuery, 200, &info); err != nil {
		return err
	}
	if info.DisplayName != f.name {
		return errors.New("unexpected test group")
	}
	host, err := helpers.BuildTenantHostUri(f.client.GetConfig().TenantId, constants.PUBLIC_POWERPLATFORM_API_DOMAIN)
	if err != nil {
		return err
	}
	if err := f.get("https://"+host+"/governance/environmentGroups/"+id+"/ruleSets?api-version=2021-10-01-preview", 204, nil); err != nil {
		return err
	}
	for _, endpoint := range []string{
		bapURL + "scopes/admin/environments" + groupQuery + "&$filter=" + url.QueryEscape("properties/parentEnvironmentGroup/id eq "+id),
		policiesURL + "environmentGroups/" + id + "/assignments" + policyQuery + "&includeRuleSetCounts=true",
	} {
		var list struct{ Value []any }
		if err := f.get(endpoint, 200, &list); err != nil {
			return err
		}
		if list.Value == nil || len(list.Value) != 0 {
			return errors.New("expected empty group without assignments")
		}
	}
	if f.policy != "" {
		return f.get(policiesURL+f.policy+policyQuery, 404, nil)
	}
	return nil
}

type expectedRule struct {
	address, id, key string
	enabled          bool
}

type persistedRule struct {
	ID     string
	Inputs map[string]bool
}

func (f *ruleFixture) rules(expected ...expectedRule) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rule := range expected {
			attrs := s.RootModule().Resources[rule.address].Primary.Attributes
			if f.policy == "" {
				f.policy = attrs["policy_id"]
			}
			if f.policy == "" || attrs["policy_id"] != f.policy || attrs["id"] != f.group+"/"+rule.id || attrs["version"] != "1.0" {
				return fmt.Errorf("unexpected identity or version for %s", rule.address)
			}
		}
		var policy struct{ RuleSets []persistedRule }
		if err := f.get(policiesURL+f.policy+policyQuery, http.StatusOK, &policy); err != nil {
			return err
		}
		if len(policy.RuleSets) != len(expected) {
			return fmt.Errorf("expected %d persisted rules, got %d", len(expected), len(policy.RuleSets))
		}
		values := map[string]map[string]bool{}
		for _, rule := range policy.RuleSets {
			values[rule.ID] = rule.Inputs
		}
		for _, rule := range expected {
			if got, ok := values[rule.id][rule.key]; !ok || got != rule.enabled {
				return fmt.Errorf("expected persisted %s.%s = %t", rule.id, rule.key, rule.enabled)
			}
		}
		return nil
	}
}

func (f *ruleFixture) destroyed(_ *terraform.State) error {
	if f.policy != "" {
		if err := f.get(policiesURL+f.policy+policyQuery, 404, nil); err != nil {
			return err
		}
	}
	if f.group != "" {
		return f.get(bapURL+"environmentGroups/"+f.group+groupQuery, 404, nil)
	}
	return nil
}
