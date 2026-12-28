// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package languages

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/customerrors"
	"github.com/microsoft/terraform-provider-power-platform/internal/helpers"
)

var _ resource.ResourceWithImportState = &Resource{}
var _ resource.ResourceWithConfigure = &Resource{}

var environmentIDPattern = regexp.MustCompile(`(?i)^(default-)?` + strings.TrimPrefix(helpers.GuidRegex, "^"))

func NewEnvironmentLanguageResource() resource.Resource {
	return &Resource{TypeInfo: helpers.TypeInfo{
		TypeName:             "environment_language",
		DefaultCreateTimeout: 150 * time.Minute,
		DefaultDeleteTimeout: 150 * time.Minute,
	}}
}

func (r *Resource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	r.ProviderTypeName = req.ProviderTypeName
	_, exit := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exit()
	resp.TypeName = r.FullTypeName()
}

func (r *Resource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	ctx, exit := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exit()
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages one additional [Dataverse language](https://learn.microsoft.com/power-platform/admin/enable-languages). If the language is already installed, Terraform adopts it without reinstalling it. Destroying the resource removes the language, including an adopted language. Create and delete each default to a 150-minute timeout. A timed-out installation may continue in Dataverse; check its status before applying again.\n\n" +
			"The provider coordinates installations per environment within one provider process. After a restart, it checks Dataverse for pending and recently completed jobs and allows up to one minute for the language list to catch up. A job name does not identify its language. There is no lock across processes: avoid concurrent applies against the same environment and verify uncertain submissions in Dataverse before retrying.\n\n" +
			"After an ambiguous removal, Terraform records the uncertainty in private state. If the language is still listed, destroy stops rather than submitting a second removal. Check Dataverse before retrying. If you confirm that the request failed and no work is pending, remove the state binding and re-import the installed language before attempting removal again. Refresh and destroy release a binding if the database is gone or the language has become the base language.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Language identifier in the format `<environment_id>/<language_code>`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"environment_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "ID of the environment with Dataverse. Changing this replaces the resource.",
				Validators:          []validator.String{stringvalidator.RegexMatches(environmentIDPattern, "expected an environment GUID, optionally prefixed with Default-")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"language_code": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Locale ID (LCID) from `powerplatform_languages` for the environment's location or macro region. If the environment omits its macro region, the provider looks it up by environment ID rather than guessing from the datacenter. The base language cannot be managed. Changing this replaces the resource.",
				Validators:          []validator.Int64{int64validator.Between(1, math.MaxInt32)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"wait_for_completion": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Wait for asynchronous installation to succeed. Defaults to `true`. When `false`, a refresh shows the language as missing until installed. Wait for installation to finish before applying again. If another installation is running or settling, a no-wait create reports that the environment is busy rather than queuing another job.",
			},
			"cleanup_language_rows": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Delete the language's customizations when removing the language. Defaults to `false`.",
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{Create: true, Read: true, Update: true, Delete: true}),
		},
	}
}

func (r *Resource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	_, exit := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exit()
	if req.ProviderData == nil {
		return
	}
	provider, ok := req.ProviderData.(*api.ProviderClient)
	if !ok || provider == nil || provider.Api == nil {
		resp.Diagnostics.AddError("Unexpected provider client", fmt.Sprintf("Expected a configured *api.ProviderClient, got %T", req.ProviderData))
		return
	}
	r.client = newLanguagesClient(provider.Api)
}

func (r *Resource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx, exit := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exit()
	var plan ResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, code := plan.EnvironmentID.ValueString(), plan.LanguageCode.ValueInt64()
	if err := r.client.ensureLanguage(ctx, plan); err != nil {
		resp.Diagnostics.AddError("Cannot provision Dataverse language", err.Error())
		return
	}
	plan.ID = types.StringValue(fmt.Sprintf("%s/%d", id, code))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *Resource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx, exit := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exit()
	var state ResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	code := state.LanguageCode.ValueInt64()
	host, _, err := r.client.languageTarget(ctx, state.EnvironmentID.ValueString(), code)
	if languageBindingGone(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot resolve Dataverse environment", err.Error())
		return
	}
	installed, err := r.client.installed(ctx, host, code)
	if err != nil {
		resp.Diagnostics.AddError("Cannot read Dataverse language", err.Error())
		return
	}
	if !installed {
		resp.State.RemoveResource(ctx)
		return
	}
	observeInstalled(host, code)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *Resource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ctx, exit := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exit()
	var plan ResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func languageBindingGone(err error) bool {
	return errors.Is(err, customerrors.ErrObjectNotFound) || errors.Is(err, errLanguageTargetGone)
}

const uncertainDeleteKey = "uncertain_deprovision"

func (r *Resource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ctx, exit := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exit()
	var state ResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	code := state.LanguageCode.ValueInt64()
	host, _, err := r.client.languageTarget(ctx, state.EnvironmentID.ValueString(), code)
	if languageBindingGone(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot resolve Dataverse environment", err.Error())
		return
	}
	installed, err := r.client.installed(ctx, host, code)
	if err != nil {
		resp.Diagnostics.AddError("Cannot read Dataverse language", err.Error())
		return
	}
	if !installed {
		return
	}
	// A timed-out request can still be running. Only absence proves that
	// it is safe to finish the destroy; presence does not authorize replay.
	uncertain, diags := req.Private.GetKey(ctx, uncertainDeleteKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(uncertain) != 0 {
		resp.Diagnostics.AddError("Unconfirmed Dataverse language removal", "The language is still listed; verify the previous deprovisioning request in Dataverse before retrying.")
		return
	}
	if err := r.client.removeLanguage(ctx, host, code, state.CleanupLanguageRows.ValueBool()); err != nil {
		if ambiguousSubmission(err) {
			resp.Diagnostics.Append(resp.Private.SetKey(ctx, uncertainDeleteKey, []byte("true"))...)
			err = fmt.Errorf("outcome unknown; verify deprovisioning in Dataverse before retrying: %w", err)
		}
		resp.Diagnostics.AddError("Cannot deprovision Dataverse language", err.Error())
	}
}

func (r *Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	ctx, exit := helpers.EnterRequestContext(ctx, r.TypeInfo, req)
	defer exit()
	id, rawCode, _ := strings.Cut(req.ID, "/")
	code, err := strconv.ParseInt(rawCode, 10, 32)
	if !environmentIDPattern.MatchString(id) || err != nil || code <= 0 || strconv.FormatInt(code, 10) != rawCode {
		resp.Diagnostics.AddError("Invalid import ID", "Expected <environment_id>/<language_code> with a positive numeric LCID.")
		return
	}
	if _, _, err := r.client.languageTarget(ctx, id, code); err != nil {
		resp.Diagnostics.AddError("Cannot import Dataverse language", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("language_code"), code)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("wait_for_completion"), true)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("cleanup_language_rows"), false)...)
}
