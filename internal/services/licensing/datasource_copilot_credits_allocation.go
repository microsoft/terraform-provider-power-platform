// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package licensing

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/datasource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/customtypes"
	"github.com/microsoft/terraform-provider-power-platform/internal/helpers"
)

var (
	_ datasource.DataSource              = &CopilotCreditsAllocationDataSource{}
	_ datasource.DataSourceWithConfigure = &CopilotCreditsAllocationDataSource{}
)

func NewCopilotCreditsAllocationDataSource() datasource.DataSource {
	return &CopilotCreditsAllocationDataSource{
		TypeInfo: helpers.TypeInfo{TypeName: "copilot_credits_allocation"},
	}
}

func (d *CopilotCreditsAllocationDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	d.ProviderTypeName = req.ProviderTypeName

	ctx, exitContext := helpers.EnterRequestContext(ctx, d.TypeInfo, req)
	defer exitContext()

	resp.TypeName = d.FullTypeName()
	tflog.Debug(ctx, fmt.Sprintf("METADATA: %s", resp.TypeName))
}

func (d *CopilotCreditsAllocationDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, d.TypeInfo, req)
	defer exitContext()

	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the current Copilot Credits allocation and capacity available to a Power Platform environment for an entitlement.\n\nAdditional Resources:\n\n* [Manage Copilot Credit allocations with Power Platform API](https://learn.microsoft.com/power-platform/admin/programmability-tutorial-manage-copilot-credit-allocations)",
		Attributes: map[string]schema.Attribute{
			"timeouts": timeouts.Attributes(ctx),
			"environment_id": schema.StringAttribute{
				Required:            true,
				CustomType:          customtypes.UUIDType{},
				MarkdownDescription: "The ID of the Power Platform environment.",
			},
			"entitlement_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The entitlement to read, for example `MCSMessages` for Copilot Credits.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"quantity": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The quantity currently allocated to the environment. A never-configured allocation is reported as zero.",
			},
			"available_quantity": schema.Float64Attribute{
				Computed:            true,
				MarkdownDescription: "The additional capacity currently available for this entitlement and environment.",
			},
			"unit": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The unit of measure reported by the availability API.",
			},
			"enforcement_rules": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The enforcement rules currently applied to the entitlement.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"rule_type": schema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "The enforcement rule type.",
						},
						"enabled": schema.BoolAttribute{
							Computed:            true,
							MarkdownDescription: "Whether the enforcement rule is enabled.",
						},
					},
				},
			},
		},
	}
}

func (d *CopilotCreditsAllocationDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, d.TypeInfo, req)
	defer exitContext()

	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*api.ProviderClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected ProviderData Type",
			fmt.Sprintf("Expected *api.ProviderClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	d.LicensingClient = NewLicensingClient(client.Api)
}

func (d *CopilotCreditsAllocationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, d.TypeInfo, req)
	defer exitContext()

	var state CopilotCreditsAllocationDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	allocation, err := d.LicensingClient.GetCopilotCreditsAllocation(ctx, state.EnvironmentId.ValueString(), state.EntitlementId.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Client error when reading %s", d.FullTypeName()), err.Error())
		return
	}
	availability, err := d.LicensingClient.GetCopilotCreditsAvailability(ctx, state.EnvironmentId.ValueString(), state.EntitlementId.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Client error when reading availability from %s", d.FullTypeName()), err.Error())
		return
	}

	state.Quantity = types.Int64Value(allocation.Allocated)
	state.AvailableQuantity = types.Float64Value(availability.AvailableQuantity)
	state.Unit = types.StringValue(availability.Unit)
	state.EnforcementRules = make([]CopilotCreditsEnforcementRuleModel, 0, len(allocation.EnforcementRules))
	for _, rule := range allocation.EnforcementRules {
		state.EnforcementRules = append(state.EnforcementRules, CopilotCreditsEnforcementRuleModel{
			RuleType: types.StringValue(rule.RuleType),
			Enabled:  types.BoolValue(rule.Enabled),
		})
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
