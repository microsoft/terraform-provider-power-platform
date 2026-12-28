// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package environment_group_rule_set

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/helpers"
)

var _ resource.ResourceWithImportState = &environmentGroupRuleResource{}
var _ resource.ResourceWithValidateConfig = &environmentGroupRuleResource{}

type environmentGroupRuleResource struct {
	helpers.TypeInfo
	client Client
}

func NewEnvironmentGroupRuleResource() resource.Resource {
	return &environmentGroupRuleResource{TypeInfo: helpers.TypeInfo{TypeName: "environment_group_rule"}}
}

func (r *environmentGroupRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	r.ProviderTypeName = req.ProviderTypeName
	resp.TypeName = r.FullTypeName()
}

func (r *environmentGroupRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*api.ProviderClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider client", fmt.Sprintf("Expected *api.ProviderClient, got %T", req.ProviderData))
		return
	}
	r.client = Client{Api: client.Api}
}

var groupPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (r *environmentGroupRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages one [environment group rule](https://learn.microsoft.com/power-platform/admin/environment-groups-rules) through the rule-based policy API. Requires Governance.RuleBasedPolicies.Write for changes. The provider verifies persisted values, not enforcement, and does not publish rules.\n\n" +
			"Use one owner per group and rule. Import an existing rule before managing it. This resource can share a group with `powerplatform_environment_group_rule_set`, but leave all rule IDs handled by that resource to it. Do not run separate writers or provider aliases concurrently for the same group.\n\n" +
			"Only policies assigned exclusively to this group without overrides can be changed. A missing policy is created and assigned. Destroy removes this rule, retaining other rules and adopted policies. Import does not transfer policy ownership. Do not rename provider-created policies: the group and policy IDs in the name identify them for last-rule cleanup.",
		Attributes: map[string]schema.Attribute{
			"id":                   schema.StringAttribute{Computed: true, MarkdownDescription: "Stable identity `<environment_group_id>/<rule_id>`."},
			"policy_id":            schema.StringAttribute{Computed: true, MarkdownDescription: "ID of the policy assigned to the group."},
			"environment_group_id": schema.StringAttribute{Required: true, MarkdownDescription: "Environment group GUID. Changes require replacement.", Validators: []validator.String{stringvalidator.RegexMatches(groupPattern, "must be a GUID")}, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"rule_id":              schema.StringAttribute{Required: true, MarkdownDescription: "Service rule set ID, for example `CanvasAppsCodeComponents`. Changes require replacement.", Validators: []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`^\S+$`), "must not be empty or contain whitespace")}, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"version":              schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("1.0"), Validators: []validator.String{stringvalidator.LengthAtLeast(1)}, MarkdownDescription: "Rule version. Defaults to `1.0`."},
			"inputs":               schema.StringAttribute{Required: true, CustomType: jsontypes.NormalizedType{}, MarkdownDescription: "JSON object of rule inputs. Use `jsonencode` to preserve booleans, numbers and nested values. The service validates rule IDs and input keys."},
		}}
}

func (r *environmentGroupRuleResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var inputs jsontypes.Normalized
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("inputs"), &inputs)...)
	if inputs.IsNull() || inputs.IsUnknown() {
		return
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(inputs.ValueString()), &object); err != nil || object == nil {
		resp.Diagnostics.AddAttributeError(path.Root("inputs"), "Invalid rule inputs", "inputs must be a JSON object.")
	}
}

func (r *environmentGroupRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	group, id, ok := strings.Cut(req.ID, "/")
	if !ok || !groupPattern.MatchString(group) || strings.TrimSpace(id) == "" {
		resp.Diagnostics.AddError("Invalid environment group rule ID", "Expected <environment_group_id>/<rule_id>.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_group_id"), group)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("rule_id"), id)...)
}

func (r *environmentGroupRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx, end := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer end()
	var state environmentGroupRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	unlock := lockGroupPolicy(state.GroupID.ValueString())
	defer unlock()
	found, err := r.refresh(ctx, &state)
	if err != nil {
		resp.Diagnostics.AddError("Reading environment group rule "+state.identity(), err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *environmentGroupRuleResource) refresh(ctx context.Context, state *environmentGroupRuleModel) (bool, error) {
	p, err := r.client.assignedPolicy(ctx, state.GroupID.ValueString(), state.PolicyID.ValueString())
	if err != nil || p == nil {
		return false, err
	}
	rule := findPolicyRuleSet(p.RuleSets, state.RuleID.ValueString())
	if rule == nil {
		return false, nil
	}
	if rule.Inputs == nil || rule.Version == "" {
		return false, fmt.Errorf("incomplete rule %s on policy %s", rule.Id, p.Id)
	}
	raw, err := json.Marshal(rule.Inputs)
	if err != nil {
		return false, err
	}
	if strings.HasSuffix(p.Name, ownerSuffix(state.GroupID.ValueString(), p.Id)) {
		state.CreatedPolicyName = p.Name
	}
	state.ID = types.StringValue(state.identity())
	state.PolicyID = types.StringValue(p.Id)
	state.Version = types.StringValue(rule.Version)
	state.Inputs = jsontypes.NewNormalizedValue(string(raw))
	return true, nil
}

func (r *environmentGroupRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx, end := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer end()
	var plan environmentGroupRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, &plan, ""); err != nil {
		resp.Diagnostics.AddError("Creating environment group rule "+plan.identity(), err.Error())
		return
	}
	// Pin the original marker for each sibling. A rename after adoption or
	// import must not turn a rule into the owner of an external policy.
	if plan.CreatedPolicyName != "" {
		marker, err := json.Marshal(plan.CreatedPolicyName)
		if err != nil {
			resp.Diagnostics.AddError("Encoding policy ownership", err.Error())
			return
		}
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, "createdPolicyName", marker)...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *environmentGroupRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ctx, end := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer end()
	var plan, state environmentGroupRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, &plan, state.PolicyID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Updating environment group rule "+plan.identity(), err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *environmentGroupRuleResource) apply(ctx context.Context, plan *environmentGroupRuleModel, expected string) error {
	group := plan.GroupID.ValueString()
	unlock := lockGroupPolicy(group)
	defer unlock()
	rule := policyRuleSetDto{Id: plan.RuleID.ValueString(), Version: plan.Version.ValueString()}
	decoder := json.NewDecoder(strings.NewReader(plan.Inputs.ValueString()))
	decoder.UseNumber()
	if err := decoder.Decode(&rule.Inputs); err != nil {
		return err
	}
	p, err := r.client.assignedPolicy(ctx, group, expected)
	if err != nil {
		return err
	}
	var id string
	if p == nil {
		if expected != "" {
			return fmt.Errorf("assignment for policy %s disappeared; refresh before retrying", expected)
		}
		id, err = r.client.createRulePolicy(ctx, group, rule)
	} else {
		id = p.Id
		if err := r.client.requireExclusive(ctx, id, group); err != nil {
			return err
		}
		for _, existing := range p.RuleSets {
			if strings.EqualFold(existing.Id, rule.Id) && (expected == "" || existing.Id != rule.Id) {
				return fmt.Errorf("rule %s already exists on policy %s; import it instead of creating a second owner", existing.Id, id)
			}
		}
		err = r.client.patchRule(ctx, id, p.Name, rule)
	}
	if err != nil {
		return err
	}
	plan.PolicyID = types.StringValue(id)
	found, err := r.refresh(ctx, plan)
	if err != nil {
		return fmt.Errorf("verifying policy %s after write: %w", id, err)
	}
	if !found {
		return fmt.Errorf("rule not visible after writing policy %s; check for an existing rule before retrying", id)
	}
	return nil
}

func (r *environmentGroupRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ctx, end := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer end()
	var state environmentGroupRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name, diags := req.Private.GetKey(ctx, "createdPolicyName")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(name) > 0 {
		if err := json.Unmarshal(name, &state.CreatedPolicyName); err != nil {
			resp.Diagnostics.AddError("Reading policy ownership", err.Error())
			return
		}
	}
	if err := r.remove(ctx, state); err != nil {
		resp.Diagnostics.AddError("Removing environment group rule "+state.identity(), err.Error())
	}
}

func (r *environmentGroupRuleResource) remove(ctx context.Context, state environmentGroupRuleModel) error {
	group := state.GroupID.ValueString()
	unlock := lockGroupPolicy(group)
	defer unlock()
	p, err := r.client.assignedPolicy(ctx, group, state.PolicyID.ValueString())
	if err != nil || p == nil {
		return err
	}
	rule := findPolicyRuleSet(p.RuleSets, state.RuleID.ValueString())
	if rule == nil {
		return nil
	}
	if err := r.client.requireExclusive(ctx, p.Id, group); err != nil {
		return err
	}
	if len(p.RuleSets) == 1 && p.Name == state.CreatedPolicyName && strings.HasSuffix(p.Name, ownerSuffix(group, p.Id)) {
		if err := r.client.deleteEnvironmentGroupAssignment(ctx, p.Id, group); err != nil {
			return err
		}
		if err := r.client.deleteUnassigned(ctx, p.Id, p.Name, p.Name, rule.Id); err != nil {
			return fmt.Errorf("detached policy %s but could not confirm cleanup; inspect it before retrying: %w", p.Id, err)
		}
		return nil
	}
	return r.client.removeRuleFromPolicy(ctx, p.Id, p.Name, rule.Id, rule.Version)
}
