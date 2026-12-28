// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package licensing

import (
	datasourcetimeouts "github.com/hashicorp/terraform-plugin-framework-timeouts/datasource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-power-platform/internal/customtypes"
	"github.com/microsoft/terraform-provider-power-platform/internal/helpers"
)

type BillingPoliciesEnvironmetsDataSource struct {
	helpers.TypeInfo
	LicensingClient Client
}

type BillingPoliciesEnvironmetsListDataSourceModel struct {
	Timeouts        timeouts.Value `tfsdk:"timeouts"`
	BillingPolicyId string         `tfsdk:"billing_policy_id"`
	Environments    []string       `tfsdk:"environments"`
}

type BillingPoliciesDataSource struct {
	helpers.TypeInfo
	LicensingClient Client
}

type BillingPoliciesListDataSourceModel struct {
	Timeouts        timeouts.Value                 `tfsdk:"timeouts"`
	BillingPolicies []BillingPolicyDataSourceModel `tfsdk:"billing_policies"`
}

type BillingPolicyDataSourceModel struct {
	Id                types.String                     `tfsdk:"id"`
	Name              types.String                     `tfsdk:"name"`
	Location          types.String                     `tfsdk:"location"`
	Status            types.String                     `tfsdk:"status"`
	BillingInstrument BillingInstrumentDataSourceModel `tfsdk:"billing_instrument"`
}

type BillingInstrumentDataSourceModel struct {
	Id             types.String `tfsdk:"id"`
	ResourceGroup  types.String `tfsdk:"resource_group"`
	SubscriptionId types.String `tfsdk:"subscription_id"`
}

type BillingPolicyEnvironmentResource struct {
	helpers.TypeInfo
	LicensingClient Client
}

type BillingPolicyEnvironmentResourceModel struct {
	Timeouts        timeouts.Value `tfsdk:"timeouts"`
	BillingPolicyId string         `tfsdk:"billing_policy_id"`
	Environments    []string       `tfsdk:"environments"`
}

type BillingPolicyResource struct {
	helpers.TypeInfo
	LicensingClient Client
}

type BillingPolicyResourceModel struct {
	Timeouts          timeouts.Value                 `tfsdk:"timeouts"`
	Id                types.String                   `tfsdk:"id"`
	Name              types.String                   `tfsdk:"name"`
	Location          types.String                   `tfsdk:"location"`
	Status            types.String                   `tfsdk:"status"`
	BillingInstrument BillingInstrumentResourceModel `tfsdk:"billing_instrument"`
}

type BillingInstrumentResourceModel struct {
	Id             types.String `tfsdk:"id"`
	ResourceGroup  types.String `tfsdk:"resource_group"`
	SubscriptionId types.String `tfsdk:"subscription_id"`
}

type CopilotCreditsAllocationResource struct {
	helpers.TypeInfo
	LicensingClient Client
}

type CopilotCreditsAllocationResourceModel struct {
	Timeouts         timeouts.Value                       `tfsdk:"timeouts"`
	EnvironmentId    customtypes.UUID                     `tfsdk:"environment_id"`
	EntitlementId    types.String                         `tfsdk:"entitlement_id"`
	Quantity         types.Int64                          `tfsdk:"quantity"`
	EnforcementRules []CopilotCreditsEnforcementRuleModel `tfsdk:"enforcement_rules"`
}

type CopilotCreditsEnforcementRuleModel struct {
	RuleType types.String `tfsdk:"rule_type"`
	Enabled  types.Bool   `tfsdk:"enabled"`
}

type CopilotCreditsAllocationDataSource struct {
	helpers.TypeInfo
	LicensingClient Client
}

type CopilotCreditsAllocationDataSourceModel struct {
	Timeouts          datasourcetimeouts.Value             `tfsdk:"timeouts"`
	EnvironmentId     customtypes.UUID                     `tfsdk:"environment_id"`
	EntitlementId     types.String                         `tfsdk:"entitlement_id"`
	Quantity          types.Int64                          `tfsdk:"quantity"`
	AvailableQuantity types.Float64                        `tfsdk:"available_quantity"`
	Unit              types.String                         `tfsdk:"unit"`
	EnforcementRules  []CopilotCreditsEnforcementRuleModel `tfsdk:"enforcement_rules"`
}

func convertDtoToModel(dto CopilotCreditsCurrencyAllocationDto, environmentId, entitlementId string) CopilotCreditsAllocationResourceModel {
	rules := make([]CopilotCreditsEnforcementRuleModel, 0, len(dto.EnforcementRules))
	for _, rule := range dto.EnforcementRules {
		rules = append(rules, CopilotCreditsEnforcementRuleModel{
			RuleType: types.StringValue(rule.RuleType),
			Enabled:  types.BoolValue(rule.Enabled),
		})
	}

	return CopilotCreditsAllocationResourceModel{
		EnvironmentId:    customtypes.NewUUIDValue(environmentId),
		EntitlementId:    types.StringValue(entitlementId),
		Quantity:         types.Int64Value(dto.Allocated),
		EnforcementRules: rules,
	}
}

func convertModelToDto(model CopilotCreditsAllocationResourceModel) CopilotCreditsCurrencyAllocationDto {
	rules := make([]CopilotCreditsEnforcementRuleDto, 0, len(model.EnforcementRules))
	for _, rule := range model.EnforcementRules {
		rules = append(rules, CopilotCreditsEnforcementRuleDto{
			RuleType: rule.RuleType.ValueString(),
			Enabled:  rule.Enabled.ValueBool(),
		})
	}

	return CopilotCreditsCurrencyAllocationDto{
		Allocated:        model.Quantity.ValueInt64(),
		CurrencyType:     model.EntitlementId.ValueString(),
		EnforcementRules: rules,
	}
}
