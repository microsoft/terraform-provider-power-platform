// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package licensing_test

import (
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/mocks"
)

func TestUnitCopilotCreditsAllocationDataSource_Validate_Read(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	mocks.ActivateEnvironmentHttpMocks()

	httpmock.RegisterResponder(http.MethodGet, copilotCreditsByEnvironmentURL(), func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/datasource/copilot_credits_allocation/Validate_Read/get_allocations.json").String()), nil
	})
	httpmock.RegisterResponder(http.MethodGet, copilotCreditsAvailabilityURL(copilotCreditsEntitlementID), func(*http.Request) (*http.Response, error) {
		return httpmock.NewStringResponse(http.StatusOK, httpmock.File("test/datasource/copilot_credits_allocation/Validate_Read/get_availability.json").String()), nil
	})

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
 data "powerplatform_copilot_credits_allocation" "copilot" {
   environment_id = "00000000-0000-0000-0000-000000000001"
   entitlement_id = "MCSMessages"
 }`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.powerplatform_copilot_credits_allocation.copilot", "environment_id", copilotCreditsEnvironmentID),
				resource.TestCheckResourceAttr("data.powerplatform_copilot_credits_allocation.copilot", "entitlement_id", copilotCreditsEntitlementID),
				resource.TestCheckResourceAttr("data.powerplatform_copilot_credits_allocation.copilot", "quantity", "100"),
				resource.TestCheckResourceAttr("data.powerplatform_copilot_credits_allocation.copilot", "available_quantity", "1000"),
				resource.TestCheckResourceAttr("data.powerplatform_copilot_credits_allocation.copilot", "unit", "Messages"),
				resource.TestCheckResourceAttr("data.powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.0.rule_type", "TenantPool"),
				resource.TestCheckResourceAttr("data.powerplatform_copilot_credits_allocation.copilot", "enforcement_rules.0.enabled", "true"),
			),
		}},
	})
}
