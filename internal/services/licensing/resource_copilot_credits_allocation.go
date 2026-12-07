// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package licensing

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/customtypes"
	"github.com/microsoft/terraform-provider-power-platform/internal/helpers"
)

var _ resource.Resource = &CopilotCreditsAllocationResource{}
var _ resource.ResourceWithImportState = &CopilotCreditsAllocationResource{}

func NewCopilotCreditsAllocationResource() resource.Resource {
	return &CopilotCreditsAllocationResource{
		TypeInfo: helpers.TypeInfo{TypeName: "copilot_credits_allocation"},
	}
}

func (r *CopilotCreditsAllocationResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	r.ProviderTypeName = req.ProviderTypeName

	ctx, exitContext := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exitContext()

	resp.TypeName = r.FullTypeName()
	tflog.Debug(ctx, fmt.Sprintf("METADATA: %s", resp.TypeName))
}

func (r *CopilotCreditsAllocationResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exitContext()

	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the Copilot Credits allocation for an entitlement in a Power Platform environment. The resource uses the full-replacement allocations API and preserves allocations for other entitlements while updating the selected entitlement. Destroying the resource resets the selected entitlement to zero credits with the `TenantPool` rule enabled.\n\nAdditional Resources:\n\n* [Manage Copilot Credit allocations with Power Platform API](https://learn.microsoft.com/power-platform/admin/programmability-tutorial-manage-copilot-credit-allocations)",
		Attributes: map[string]schema.Attribute{
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: true,
				Read:   true,
				Update: true,
				Delete: true,
			}),
			"environment_id": schema.StringAttribute{
				Required:            true,
				CustomType:          customtypes.UUIDType{},
				MarkdownDescription: "The ID of the Power Platform environment whose allocation is managed.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"entitlement_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The entitlement to allocate, for example `MCSMessages` for Copilot Credits.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"quantity": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "The quantity assigned to the environment. The quantity must be non-negative and cannot exceed the capacity available to the environment.",
				Validators: []validator.Int64{
					int64validator.AtLeast(0),
				},
			},
			"enforcement_rules": schema.ListNestedAttribute{
				Required:            true,
				MarkdownDescription: "Rules that control what happens when the environment consumes its allocation. The `TenantPool` rule controls drawing from unallocated tenant capacity.",
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"rule_type": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "The enforcement rule type. Supported values are `TenantPool`, `Alert`, `PayGo`, `Deny`, and `Throttle`.",
							Validators: []validator.String{
								stringvalidator.OneOf("TenantPool", "Alert", "PayGo", "Deny", "Throttle"),
							},
						},
						"enabled": schema.BoolAttribute{
							Required:            true,
							MarkdownDescription: "Whether the enforcement rule is enabled.",
						},
					},
				},
			},
		},
	}
}

func (r *CopilotCreditsAllocationResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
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
	r.LicensingClient = NewLicensingClient(client.Api)
}

func (r *CopilotCreditsAllocationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exitContext()

	var plan CopilotCreditsAllocationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	allocation := convertModelToDto(plan)
	if err := r.LicensingClient.SetCopilotCreditsAllocation(ctx, plan.EnvironmentId.ValueString(), allocation); err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Client error when creating %s", r.FullTypeName()), err.Error())
		return
	}

	current, err := r.LicensingClient.GetCopilotCreditsAllocation(ctx, plan.EnvironmentId.ValueString(), plan.EntitlementId.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Client error when reading %s after creation", r.FullTypeName()), err.Error())
		return
	}
	state := convertDtoToModel(current, plan.EnvironmentId.ValueString(), plan.EntitlementId.ValueString())
	state.Timeouts = plan.Timeouts
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *CopilotCreditsAllocationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exitContext()

	var state CopilotCreditsAllocationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	allocation, err := r.LicensingClient.GetCopilotCreditsAllocation(ctx, state.EnvironmentId.ValueString(), state.EntitlementId.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Client error when reading %s", r.FullTypeName()), err.Error())
		return
	}

	refreshed := convertDtoToModel(allocation, state.EnvironmentId.ValueString(), state.EntitlementId.ValueString())
	refreshed.Timeouts = state.Timeouts
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *CopilotCreditsAllocationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exitContext()

	var plan CopilotCreditsAllocationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	allocation := convertModelToDto(plan)
	if err := r.LicensingClient.SetCopilotCreditsAllocation(ctx, plan.EnvironmentId.ValueString(), allocation); err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Client error when updating %s", r.FullTypeName()), err.Error())
		return
	}

	current, err := r.LicensingClient.GetCopilotCreditsAllocation(ctx, plan.EnvironmentId.ValueString(), plan.EntitlementId.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Client error when reading %s after update", r.FullTypeName()), err.Error())
		return
	}
	state := convertDtoToModel(current, plan.EnvironmentId.ValueString(), plan.EntitlementId.ValueString())
	state.Timeouts = plan.Timeouts
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *CopilotCreditsAllocationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exitContext()

	var state CopilotCreditsAllocationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.LicensingClient.ResetCopilotCreditsAllocation(ctx, state.EnvironmentId.ValueString(), state.EntitlementId.ValueString()); err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Client error when deleting %s", r.FullTypeName()), err.Error())
	}
}

func (r *CopilotCreditsAllocationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exitContext()

	parts := strings.SplitN(req.ID, "/", 2)
	if len(parts) != 2 || !regexp.MustCompile(helpers.GuidRegex).MatchString(parts[0]) || strings.TrimSpace(parts[1]) == "" {
		resp.Diagnostics.AddError(
			"Invalid import identifier",
			fmt.Sprintf("Expected %q, got %q.", "<environment_id>/<entitlement_id>", req.ID),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_id"), customtypes.NewUUIDValue(parts[0]))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("entitlement_id"), strings.TrimSpace(parts[1]))...)
}
