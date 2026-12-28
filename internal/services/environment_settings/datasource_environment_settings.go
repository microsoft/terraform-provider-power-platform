// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package environment_settings

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/helpers"
)

var (
	_ datasource.DataSource              = &EnvironmentSettingsDataSource{}
	_ datasource.DataSourceWithConfigure = &EnvironmentSettingsDataSource{}
)

func NewEnvironmentSettingsDataSource() *EnvironmentSettingsDataSource {
	return &EnvironmentSettingsDataSource{
		TypeInfo: helpers.TypeInfo{
			TypeName: "environment_settings",
		},
	}
}

func (d *EnvironmentSettingsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, d.TypeInfo, req)
	defer exitContext()

	if req.ProviderData == nil {
		// ProviderData will be null when Configure is called from ValidateConfig.  It's ok.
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
	d.EnvironmentSettingsClient = newEnvironmentSettingsClient(client.Api)
}

func (d *EnvironmentSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, d.TypeInfo, req)
	defer exitContext()
	var state EnvironmentSettingsDataSourceModel

	tflog.Debug(ctx, fmt.Sprintf("READ DATASOURCE ENVIRONMENT SETTINGS START: %s", d.FullTypeName()))

	resp.Diagnostics.Append(resp.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if state.EnvironmentId.ValueString() == "" {
		resp.Diagnostics.AddError("environment_id connot be an empty string", "environment_id connot be an empty string")
		return
	}

	dvExits, err := d.EnvironmentSettingsClient.DataverseExists(ctx, state.EnvironmentId.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Client error when checking if Dataverse exists in environment '%s'", state.EnvironmentId.ValueString()), err.Error())
	}

	if !dvExits {
		resp.Diagnostics.AddError(fmt.Sprintf("No Dataverse exists in environment '%s'", state.EnvironmentId.ValueString()), "")
		return
	}

	envSettings, err := d.EnvironmentSettingsClient.GetEnvironmentSettings(ctx, state.EnvironmentId.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Client error when reading %s", d.FullTypeName()), err.Error())
		return
	}

	state, err = convertFromEnvironmentSettingsDto[EnvironmentSettingsDataSourceModel](envSettings, state.Timeouts)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error converting environment settings: %s", d.FullTypeName()), err.Error())
		return
	}

	diags := resp.State.Set(ctx, &state)

	tflog.Debug(ctx, fmt.Sprintf("READ DATASOURCE ENVIRONMENT SETTINGS END: %s", d.FullTypeName()))

	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

func (d *EnvironmentSettingsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	ctx, exitContext := helpers.EnterRequestContext(ctx, d.TypeInfo, req)
	defer exitContext()
	resp.Schema = schema.Schema{
		MarkdownDescription: "Power Platform Environment Settings Data Source. Power Platform Settings are configuration options that apply to a specific environment. They control various aspects of Power Platform features and behaviors, See [Environment Settings Overview](https://learn.microsoft.com/power-platform/admin/admin-settings) for more details.  While this data source provides access to some specific environment settings, many environment settings are stored as records in Dataverse.  You may be able to read those settings using the [`powerplatform_data_records` resource](./data_records).",
		Attributes: map[string]schema.Attribute{
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: false,
				Update: false,
				Delete: false,
				Read:   false,
			}),
			"environment_id": schema.StringAttribute{
				MarkdownDescription: "Unique environment id (guid)",
				Required:            true,
			},
			"audit_and_logs": schema.SingleNestedAttribute{
				MarkdownDescription: "Audit and Logs",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"plugin_trace_log_setting": schema.StringAttribute{
						MarkdownDescription: "Plugin trace log setting. Available options: Off, Exception, All. See [Plugin Trace Log Settings Overview](https://learn.microsoft.com/power-apps/developer/data-platform/logging-tracing) for more details.",
						Optional:            true,
						Validators: []validator.String{
							stringvalidator.OneOf("Off", "Exception", "All"),
						},
					},
					"audit_settings": schema.SingleNestedAttribute{
						MarkdownDescription: "Audit Settings. See [Audit Settings Overview](https://learn.microsoft.com/power-platform/admin/system-settings-dialog-box-auditing-tab) for more details.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"is_audit_enabled": schema.BoolAttribute{
								MarkdownDescription: "Is audit enabled",
								Optional:            true,
							},
							"is_user_access_audit_enabled": schema.BoolAttribute{
								MarkdownDescription: "Is user access audit enabled",
								Optional:            true,
							},
							"is_read_audit_enabled": schema.BoolAttribute{
								MarkdownDescription: "Is read audit enabled",
								Optional:            true,
							},
							"log_retention_period_in_days": schema.Int32Attribute{
								MarkdownDescription: "Retain these logs for. See [Start/stop auditing for an environment and set retention policy](https://learn.microsoft.com/power-platform/admin/manage-dataverse-auditing#startstop-auditing-for-an-environment-and-set-retention-policy) You can set a retention period for how long audit logs are kept in an environment. Under Retain these logs for, choose the period of time you wish to retain the logs.",
								Optional:            true,
							},
						},
					},
				},
			},
			"email": schema.SingleNestedAttribute{
				MarkdownDescription: "Email",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"email_settings": schema.SingleNestedAttribute{
						MarkdownDescription: "Email Settings. See [Email Settings Overview](https://learn.microsoft.com/power-platform/admin/settings-email) for more details.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"max_upload_file_size_in_bytes": schema.Int64Attribute{
								MarkdownDescription: "Maximum file size that can be uploaded to the environment",
								Optional:            true,
							},
						},
					},
				},
			},
			"privacy_and_security": schema.SingleNestedAttribute{
				MarkdownDescription: "Privacy and security settings returned by Dataverse.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"blocked_mime_types": schema.SetAttribute{
						MarkdownDescription: "Blocked MIME types. An allow list takes precedence over the block list.",
						ElementType:         types.StringType,
						Computed:            true,
					},
					"enable_content_security_policy": schema.BoolAttribute{
						MarkdownDescription: "Enable Content Security Policy for model-driven apps.",
						Computed:            true,
					},
					"enable_content_security_policy_for_canvas": schema.BoolAttribute{
						MarkdownDescription: "Enable Content Security Policy for canvas apps.",
						Computed:            true,
					},
					"report_script_errors": schema.StringAttribute{
						MarkdownDescription: "Script error reporting preference: `NoPreference`, `AskForPermission`, `AutomaticallySend`, or `NeverSend`.",
						Computed:            true,
					},
					"ip_based_storage_access_signature_mode": schema.StringAttribute{
						MarkdownDescription: "Storage SAS IP restriction mode: `IpBindingOnly`, `IpFirewallOnly`, `IpBindingAndIpFirewall`, or `IpBindingOrIpFirewall`. This does not enable restrictions or configure IP ranges. See [SAS IP restrictions](https://learn.microsoft.com/power-platform/admin/security/data-storage#storage-shared-access-signature-sas-ip-restriction).",
						Computed:            true,
					},
					"blocked_attachment_extensions": schema.SetAttribute{
						ElementType:         types.StringType,
						MarkdownDescription: "Blocked attachment extensions enforced at the environment level.",
						Optional:            true,
					},
				},
			},
			"product": schema.SingleNestedAttribute{
				MarkdownDescription: "Product",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"behavior_settings": schema.SingleNestedAttribute{
						MarkdownDescription: "Behavior Settings.See [Behavior Settings Overview](https://learn.microsoft.com/power-platform/admin/settings-behavior) for more details.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"show_dashboard_cards_in_expanded_state": schema.BoolAttribute{
								MarkdownDescription: "Show dashboard cards in expanded state",
								Optional:            true,
							},
						},
					},
					"features": schema.SingleNestedAttribute{
						MarkdownDescription: "Features. See [Features Overview](https://learn.microsoft.com/power-platform/admin/settings-features) for more details.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"power_apps_component_framework_for_canvas_apps": schema.BoolAttribute{
								MarkdownDescription: "Power Apps component framework for canvas apps",
								Optional:            true,
							},
							"enable_powerapps_maker_bot": schema.BoolAttribute{
								MarkdownDescription: "Enable new AI-powered Copilot features for people who make apps. [Learn more](https://go.microsoft.com/fwlink/?linkid=2223555)",
								Optional:            true,
							},
							"enable_access_to_session_transcripts_for_copilot_studio": schema.BoolAttribute{
								MarkdownDescription: "Allow agent access owners and editors to see session transcripts from conversations interactions in their agents.",
								Optional:            true,
							},
							"enable_transcript_recording_for_copilot_studio": schema.BoolAttribute{
								MarkdownDescription: "Allow conversation transcripts and their associated metadata to be saved in Dataverse (required for enhanced reporting).",
								Optional:            true,
							},
							"enable_copilot_studio_share_data_with_viva_insights": schema.BoolAttribute{
								MarkdownDescription: "Allow Copilot Studio to share data with Viva Insights.",
								Optional:            true,
							},
							"enable_copilot_studio_cross_geo_share_data_with_viva_insights": schema.BoolAttribute{
								MarkdownDescription: "Allow cross-geo sharing of aggregated analytics data if your tenant preferred data location for Viva Insights is different from the location of your Copilot Studio environment.",
								Optional:            true,
							},
							"enable_preview_and_experimental_ai_models": schema.BoolAttribute{
								MarkdownDescription: "Let people use AI models that are experimental or in preview to make agents, prompts, apps, flow and more in Copilot Studio. [Learn more](https://go.microsoft.com/fwlink/?linkid=2331400)",
								Optional:            true,
							},
							"enable_ai_prompts": schema.BoolAttribute{
								MarkdownDescription: "Enable the AI prompts feature in Power Platform and Copilot Studio. [Learn more](https://go.microsoft.com/fwlink/?linkid=2283738)",
								Optional:            true,
							},
							// /SaveSettingValue() settings
							"enable_copilot_answer_control": schema.BoolAttribute{
								MarkdownDescription: "Allow canvas editors to insert the Copilot answer component, which allows users to receive an AI-powered answer to a predefined data query.",
								Optional:            true,
							},
							"enable_ai_powered_chat": schema.StringAttribute{
								MarkdownDescription: "Allow users to analyze data using an AI-powered chat experience in [canvas](https://go.microsoft.com/fwlink/?linkid=2244583) and [model-driven apps](https://go.microsoft.com/fwlink/?linkid=2244584). [Learn more](https://go.microsoft.com/fwlink/?linkid=2247541) [Requires Copilot licensing](https://go.microsoft.com/fwlink/?linkid=2263413)",
								Optional:            true,
								Validators: []validator.String{
									stringvalidator.OneOf(ON, OFF, DEFAULT),
								},
							},
							"ai_form_fill_automatic_suggestions": schema.StringAttribute{
								MarkdownDescription: "Allows AI to generate automatic suggestions",
								Optional:            true,
								Validators: []validator.String{
									stringvalidator.OneOf(ON, OFF, DEFAULT),
								},
							},
							"ai_form_fill_smart_paste_and_file_suggestions": schema.StringAttribute{
								MarkdownDescription: "Allows AI to provide smart paste and file suggestions",
								Optional:            true,
								Validators: []validator.String{
									stringvalidator.OneOf(ON, OFF, DEFAULT),
								},
							},
							"ai_form_fill_toolbar": schema.StringAttribute{
								MarkdownDescription: "Allows AI to provide a form fill toolbar with suggestions",
								Optional:            true,
								Validators: []validator.String{
									stringvalidator.OneOf(ON, OFF, DEFAULT),
								},
							},
							"natural_language_grid_and_view_search": schema.StringAttribute{
								MarkdownDescription: "Find your data in model-driven app views with the help of Copilot. [Learn more](https://go.microsoft.com/fwlink/?linkid=2281374)",
								Optional:            true,
								Validators: []validator.String{
									stringvalidator.OneOf(ALL_USERS, USER_AS_FEATURE_BECOMES_AVAILABLE, NO_ONE),
								},
							},
							"allow_ai_to_generate_charts": schema.StringAttribute{
								MarkdownDescription: "Allow AI to generate charts to visualize the data in a view. [Learn more](https://go.microsoft.com/fwlink/?linkid=2300297)",
								Optional:            true,
								Validators: []validator.String{
									stringvalidator.OneOf(ON, OFF, AUTO),
								},
							},
							// end /SaveSettingValue() settings
						},
					},
					"security": schema.SingleNestedAttribute{
						MarkdownDescription: "Security. See [Security Overview](https://learn.microsoft.com/en-us/power-platform/admin/settings-privacy-security) for more details.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"enable_ip_based_cookie_binding": schema.BoolAttribute{
								MarkdownDescription: "Enable IP based cookie binding",
								Optional:            true,
							},
							"enable_ip_based_firewall_rule": schema.BoolAttribute{
								MarkdownDescription: "Enable IP based firewall rule",
								Optional:            true,
							},
							"allowed_ip_range_for_firewall": schema.SetAttribute{
								MarkdownDescription: "Allowed IP range for firewall",
								Optional:            true,
								ElementType:         types.StringType,
							},
							"allowed_service_tags_for_firewall": schema.SetAttribute{
								MarkdownDescription: "Allowed service tags for firewall",
								Optional:            true,
								ElementType:         types.StringType,
							},
							"allow_application_user_access": schema.BoolAttribute{
								MarkdownDescription: "Allow application user access",
								Optional:            true,
							},
							"allow_microsoft_trusted_service_tags": schema.BoolAttribute{
								MarkdownDescription: "Allow Microsoft trusted service tags",
								Optional:            true,
							},
							"enable_ip_based_firewall_rule_in_audit_mode": schema.BoolAttribute{
								MarkdownDescription: "Enable IP based firewall rule in audit mode",
								Optional:            true,
							},
							"reverse_proxy_ip_addresses": schema.SetAttribute{
								MarkdownDescription: "Reverse proxy IP addresses",
								ElementType:         types.StringType,
								Optional:            true,
							},
						},
					},
				},
			},
		},
	}
}

func (d *EnvironmentSettingsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	// update our own internal storage of the provider type name.
	d.ProviderTypeName = req.ProviderTypeName

	ctx, exitContext := helpers.EnterRequestContext(ctx, d.TypeInfo, req)
	defer exitContext()

	// Set the type name for the resource to providername_resourcename.
	resp.TypeName = d.FullTypeName()
	tflog.Debug(ctx, fmt.Sprintf("METADATA: %s", resp.TypeName))
}
