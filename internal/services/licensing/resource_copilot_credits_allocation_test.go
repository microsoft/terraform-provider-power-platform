// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package licensing_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/mocks"
)

const (
	copilotCreditsEnvironmentID = "00000000-0000-0000-0000-000000000001"
	copilotCreditsEntitlementID = "MCSMessages"
	copilotCreditsAllocationURL = "https://api.powerplatform.com/licensing/allocationsV2?api-version=2024-10-01"
)

type copilotCreditsPutRequest struct {
	Scope                 copilotCreditsScope                `json:"scope"`
	AllocatedEntitlements []copilotCreditsEntitlementRequest `json:"allocatedEntitlements"`
}

type copilotCreditsScope struct {
	EnvironmentID string `json:"environmentId"`
}

type copilotCreditsEntitlementRequest struct {
	EntitlementID    string                   `json:"entitlementId"`
	Allocation       copilotCreditsQuantity   `json:"allocation"`
	EnforcementRules []copilotCreditsRuleData `json:"enforcementRules"`
}

type copilotCreditsQuantity struct {
	Quantity int64 `json:"quantity"`
}

type copilotCreditsRuleData struct {
	RuleType string `json:"ruleType"`
	Enabled  bool   `json:"enabled"`
}

func copilotCreditsAvailabilityURL(entitlementID string) string {
	return "https://api.powerplatform.com/licensing/allocationsV2/availability?%24filter=environmentId+eq+%2700000000-0000-0000-0000-000000000001%27+and+EntitlementId+in+%28%27" + entitlementID + "%27%29&api-version=2024-10-01"
}

func copilotCreditsByEnvironmentURL() string {
	return "https://api.powerplatform.com/licensing/allocationsByEnvironment/" + copilotCreditsEnvironmentID + "?api-version=2024-10-01"
}

func registerCopilotCreditsMocks(t *testing.T) *int {
	t.Helper()

	quantity := 0
	putCalls := 0

	httpmock.RegisterResponder(http.MethodGet, copilotCreditsByEnvironmentURL(), func(*http.Request) (*http.Response, error) {
		fixture := fmt.Sprintf("test/resource/copilot_credits_allocation/Validate_CRUD/get_allocations_%d.json", quantity)
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File(fixture).String()), nil
	})
	httpmock.RegisterResponder(http.MethodGet, copilotCreditsAvailabilityURL(copilotCreditsEntitlementID), func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/get_availability.json").String()), nil
	})
	httpmock.RegisterResponder(http.MethodPut, copilotCreditsAllocationURL, func(req *http.Request) (*http.Response, error) {
		defer req.Body.Close()
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}

		var request copilotCreditsPutRequest
		if err := json.Unmarshal(body, &request); err != nil {
			return nil, err
		}
		if request.Scope.EnvironmentID != copilotCreditsEnvironmentID {
			t.Fatalf("unexpected environment scope %q", request.Scope.EnvironmentID)
		}
		if len(request.AllocatedEntitlements) != 2 {
			t.Fatalf("PUT did not replace the full allocation record: got %d entitlements", len(request.AllocatedEntitlements))
		}
		for _, entitlement := range request.AllocatedEntitlements {
			if entitlement.EntitlementID == copilotCreditsEntitlementID {
				quantity = int(entitlement.Allocation.Quantity)
			}
		}
		putCalls++
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/put_allocation.json").String()), nil
	})

	return &putCalls
}

func TestUnitCopilotCreditsAllocationResource_Validate_CRUD(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	mocks.ActivateEnvironmentHttpMocks()
	putCalls := registerCopilotCreditsMocks(t)

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: copilotCreditsAllocationConfig(100, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "environment_id", copilotCreditsEnvironmentID),
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "entitlement_id", copilotCreditsEntitlementID),
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "quantity", "100"),
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.#", "1"),
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.0.rule_type", "TenantPool"),
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.0.enabled", "true"),
				),
			},
			{
				Config: copilotCreditsAllocationConfig(200, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "quantity", "200"),
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.0.enabled", "false"),
				),
			},
			{
				ResourceName:                         "powerplatform_copilot_credits_allocation.copilot",
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "environment_id",
				ImportStateId:                        copilotCreditsEnvironmentID + "/" + copilotCreditsEntitlementID,
			},
		},
	})

	if *putCalls < 3 {
		t.Fatalf("expected create, update, and delete PUT requests; got %d", *putCalls)
	}
}

func TestUnitCopilotCreditsAllocationResource_Validate_404Defaults(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	mocks.ActivateEnvironmentHttpMocks()

	httpmock.RegisterResponder(http.MethodGet, copilotCreditsByEnvironmentURL(), func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusNotFound, httpmock.File("test/resource/copilot_credits_allocation/Validate_404Defaults/get_not_found.json").String()), nil
	})
	httpmock.RegisterResponder(http.MethodGet, copilotCreditsAvailabilityURL(copilotCreditsEntitlementID), func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/get_availability.json").String()), nil
	})
	httpmock.RegisterResponder(http.MethodPut, copilotCreditsAllocationURL, func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/put_allocation.json").String()), nil
	})

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: copilotCreditsAllocationConfig(0, true),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "quantity", "0"),
				resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.0.rule_type", "TenantPool"),
				resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.0.enabled", "true"),
			),
		}},
	})
}

func TestUnitCopilotCreditsAllocationResource_Validate_Availability(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	mocks.ActivateEnvironmentHttpMocks()

	httpmock.RegisterResponder(http.MethodGet, copilotCreditsByEnvironmentURL(), func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/get_allocations_0.json").String()), nil
	})
	httpmock.RegisterResponder(http.MethodGet, copilotCreditsAvailabilityURL(copilotCreditsEntitlementID), func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/resource/copilot_credits_allocation/Validate_Availability/get_availability.json").String()), nil
	})

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      copilotCreditsAllocationConfig(11, true),
			ExpectError: regexp.MustCompile(`requested quantity 11 exceeds the 10.*MCSMessages.*available`),
		}},
	})
}

func TestUnitCopilotCreditsAllocationResource_Validate_AvailabilityIncludesCurrentAllocation(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	mocks.ActivateEnvironmentHttpMocks()

	httpmock.RegisterResponder(http.MethodGet, copilotCreditsByEnvironmentURL(), func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/get_allocations_100.json").String()), nil
	})
	httpmock.RegisterResponder(http.MethodGet, copilotCreditsAvailabilityURL(copilotCreditsEntitlementID), func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/resource/copilot_credits_allocation/Validate_Availability/get_availability.json").String()), nil
	})
	httpmock.RegisterResponder(http.MethodPut, copilotCreditsAllocationURL, func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/put_allocation.json").String()), nil
	})

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: copilotCreditsAllocationConfig(100, true),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "quantity", "100"),
			),
		}},
	})
}

func TestUnitCopilotCreditsAllocationResource_Validate_TenantPoolLockedByPolicy(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	mocks.ActivateEnvironmentHttpMocks()

	httpmock.RegisterResponder(http.MethodGet, copilotCreditsByEnvironmentURL(), func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/get_allocations_0.json").String()), nil
	})
	httpmock.RegisterResponder(http.MethodGet, copilotCreditsAvailabilityURL(copilotCreditsEntitlementID), func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/get_availability.json").String()), nil
	})
	httpmock.RegisterResponder(http.MethodPut, copilotCreditsAllocationURL, func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusConflict, httpmock.File("test/resource/copilot_credits_allocation/Validate_TenantPoolLockedByPolicy/put_conflict.json").String()), nil
	})

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      copilotCreditsAllocationConfig(100, false),
			ExpectError: regexp.MustCompile(`(?s)TenantPoolLockedByPolicy.*environment group.*republish.*remove the environment`),
		}},
	})
}

func TestUnitCopilotCreditsAllocationResource_Validate_Configuration(t *testing.T) {
	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      copilotCreditsAllocationConfig(-1, true),
				ExpectError: regexp.MustCompile(`quantity.*at least 0`),
			},
			{
				Config: `resource "powerplatform_copilot_credits_allocation" "copilot" {
					environment_id = "00000000-0000-0000-0000-000000000001"
					entitlement_id = "MCSMessages"
					quantity = 0
					enforcement_rules = [{ rule_type = "Unknown", enabled = true }]
				}`,
				ExpectError: regexp.MustCompile(`rule_type.*(TenantPool|Alert|PayGo|Deny|Throttle)`),
			},
		},
	})
}

func TestAccCopilotCreditsAllocationResource_Validate_CRUD(t *testing.T) {
	name := "tf-test-copilot-credits-" + mocks.TestName()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: copilotCreditsAcceptanceConfig(name, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "entitlement_id", copilotCreditsEntitlementID),
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "quantity", "0"),
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.0.rule_type", "TenantPool"),
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.0.enabled", "true"),
					resource.TestCheckResourceAttr("data.powerplatform_copilot_credits_allocation.copilot", "quantity", "0"),
				),
			},
			{
				Config: copilotCreditsAcceptanceConfig(name, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.0.enabled", "false"),
					resource.TestCheckResourceAttr("data.powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.0.enabled", "false"),
				),
			},
		},
	})
}

func copilotCreditsAllocationConfig(quantity int64, tenantPoolEnabled bool) string {
	return fmt.Sprintf(`
resource "powerplatform_copilot_credits_allocation" "copilot" {
  environment_id = %q
  entitlement_id = %q
  quantity       = %d

  enforcement_rules = [{
    rule_type = "TenantPool"
    enabled   = %t
  }]
}
`, copilotCreditsEnvironmentID, copilotCreditsEntitlementID, quantity, tenantPoolEnabled)
}

func copilotCreditsAcceptanceConfig(name string, tenantPoolEnabled bool) string {
	return fmt.Sprintf(`
resource "powerplatform_environment" "allocation" {
  display_name     = %q
  location         = "unitedstates"
  environment_type = "Sandbox"
}

resource "powerplatform_copilot_credits_allocation" "copilot" {
  environment_id = powerplatform_environment.allocation.id
  entitlement_id = "MCSMessages"
  quantity       = 0

  enforcement_rules = [{
    rule_type = "TenantPool"
    enabled   = %t
  }]
}

data "powerplatform_copilot_credits_allocation" "copilot" {
  environment_id = powerplatform_environment.allocation.id
  entitlement_id = "MCSMessages"

  depends_on = [powerplatform_copilot_credits_allocation.copilot]
}
`, name, tenantPoolEnabled)
}
