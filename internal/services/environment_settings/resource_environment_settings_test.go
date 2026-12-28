// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package environment_settings_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"

	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/mocks"
	"github.com/stretchr/testify/require"
)

type settingsMock struct {
	organization   map[string]any
	privacyPatches []map[string]any
}

func registerStandardEnvironmentSettingsResponders(t *testing.T) *settingsMock {
	t.Helper()
	var organizations struct {
		Value []map[string]any `json:"value"`
	}
	if err := json.Unmarshal([]byte(httpmock.File("tests/resources/Validate_Create_Empty_Settings/get_organisations_1.json").String()), &organizations); err != nil {
		t.Fatal(err)
	}
	if len(organizations.Value) != 1 {
		t.Fatal("expected one organization in the fixture")
	}
	organization := organizations.Value[0]
	organization["powerappsmakerbotenabled"] = false
	organization["bounddashboarddefaultcardexpanded"] = false

	type backendSetting struct {
		Name     string
		Value    string
		DataType int
	}
	var backend struct {
		SettingDetailCollection []backendSetting
	}
	if err := json.Unmarshal([]byte(httpmock.File("tests/resources/Validate_Create_Empty_Settings/get_retrievesettinglist.json").String()), &backend); err != nil {
		t.Fatal(err)
	}

	httpmock.RegisterResponder("GET", "https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments/00000000-0000-0000-0000-000000000001?api-version=2023-06-01",
		httpmock.NewStringResponder(http.StatusOK, httpmock.File("tests/resources/Validate_Create_Empty_Settings/get_environment_00000000-0000-0000-0000-000000000001.json").String()))
	httpmock.RegisterResponder("GET", "https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations",
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewJsonResponse(http.StatusOK, organizations)
		})
	httpmock.RegisterResponder("GET", "https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/RetrieveSettingList%28%29",
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewJsonResponse(http.StatusOK, backend)
		})
	httpmock.RegisterResponder("POST", "https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/SaveSettingValue%28%29",
		func(req *http.Request) (*http.Response, error) {
			var setting struct {
				SettingName string
				Value       string
			}
			if err := json.NewDecoder(req.Body).Decode(&setting); err != nil {
				return nil, err
			}
			for index := range backend.SettingDetailCollection {
				detail := &backend.SettingDetailCollection[index]
				if detail.Name == setting.SettingName {
					detail.Value = setting.Value
				}
			}
			return httpmock.NewStringResponse(http.StatusNoContent, ""), nil
		})
	mock := &settingsMock{organization: organization}
	httpmock.RegisterResponder("PATCH", "https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations%2843f51247-aee6-ee11-9048-000d3a688755%29",
		func(req *http.Request) (*http.Response, error) {
			var payload map[string]any
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				return nil, err
			}
			for _, field := range []string{
				"enableipbasedcookiebinding", "enableipbasedfirewallrule", "allowediprangeforfirewall",
				"allowedservicetagsforfirewall", "allowapplicationuseraccess", "allowmicrosofttrustedservicetags",
				"enableipbasedfirewallruleinauditmode", "reverseproxyipaddresses",
			} {
				if _, exists := payload[field]; exists {
					return nil, fmt.Errorf("unexpected security field %s in Standard Environment PATCH", field)
				}
			}
			for field, value := range payload {
				organization[field] = value
			}
			privacy := map[string]any{}
			for _, key := range []string{"blockedattachments", "blockedmimetypes", "iscontentsecuritypolicyenabled", "iscontentsecuritypolicyenabledforcanvas", "reportscripterrors", "ipbasedstorageaccesssignaturemode"} {
				if value, ok := payload[key]; ok {
					privacy[key] = value
				}
			}
			mock.privacyPatches = append(mock.privacyPatches, privacy)
			return httpmock.NewStringResponse(http.StatusNoContent, ""), nil
		})
	return mock
}

func TestUnitTestEnvironmentSettingsResource_StandardEnvironment_ProductUpdates(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		security  string
		lifecycle string
	}{
		{name: "omitted"},
		{name: "null", security: "security = null"},
		{name: "ignored", security: "security = null", lifecycle: "lifecycle { ignore_changes = [product.security] }"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			httpmock.Activate()
			defer httpmock.DeactivateAndReset()
			mock := registerStandardEnvironmentSettingsResponders(t)

			steps := []resource.TestStep{}
			for _, enabled := range []bool{false, true} {
				steps = append(steps, resource.TestStep{
					Config: fmt.Sprintf(`
						resource "powerplatform_environment_settings" "settings" {
							environment_id = "00000000-0000-0000-0000-000000000001"
							product = {
								features = { enable_powerapps_maker_bot = %t }
								behavior_settings = { show_dashboard_cards_in_expanded_state = %t }
								%s
							}
							%s
						}`, enabled, enabled, testCase.security, testCase.lifecycle),
					Check: resource.ComposeAggregateTestCheckFunc(
						resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_powerapps_maker_bot", fmt.Sprint(enabled)),
						resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.behavior_settings.show_dashboard_cards_in_expanded_state", fmt.Sprint(enabled)),
					),
				})
			}
			resource.Test(t, resource.TestCase{
				IsUnitTest:               true,
				ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
				Steps:                    steps,
			})
			if len(mock.privacyPatches) != 2 || len(mock.privacyPatches[0])+len(mock.privacyPatches[1]) != 0 {
				t.Errorf("expected no privacy settings in create and update PATCH requests, got %v", mock.privacyPatches)
			}
		})
	}
}

func TestUnitTestEnvironmentSettingsResource_PrivacyLegacyState(t *testing.T) {
	const resourceType = "powerplatform_environment_settings"
	server, err := mocks.TestUnitTestProtoV6ProviderFactories["powerplatform"]()
	require.NoError(t, err)
	schemas, err := server.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	schema := schemas.ResourceSchemas[resourceType]
	require.Equal(t, int64(0), schema.Version)

	// 4.3.0 stored only blocked_attachment_extensions in this object.
	upgraded, err := server.UpgradeResourceState(t.Context(), &tfprotov6.UpgradeResourceStateRequest{
		TypeName: resourceType,
		Version:  0,
		RawState: &tfprotov6.RawState{JSON: []byte(`{
			"privacy_and_security":{"blocked_attachment_extensions":["exe"]},
			"email":{"email_settings":{"max_upload_file_size_in_bytes":5242880}}
		}`)},
	})
	require.NoError(t, err)
	require.Empty(t, upgraded.Diagnostics)
	state, err := upgraded.UpgradedState.Unmarshal(schema.ValueType())
	require.NoError(t, err)
	var root, privacy map[string]tftypes.Value
	require.NoError(t, state.As(&root))
	require.NoError(t, root["privacy_and_security"].As(&privacy))
	var extensions []tftypes.Value
	require.NoError(t, privacy["blocked_attachment_extensions"].As(&extensions))
	require.Equal(t, []tftypes.Value{tftypes.NewValue(tftypes.String, "exe")}, extensions)
	newKeys := []string{"blocked_mime_types", "enable_content_security_policy", "enable_content_security_policy_for_canvas", "report_script_errors", "ip_based_storage_access_signature_mode"}
	for _, key := range newKeys {
		require.Contains(t, privacy, key)
		require.True(t, privacy[key].IsNull(), key)
	}

	// Simulate -refresh=false: plan directly against upgraded state, without Read.
	const email = `"email":{"email_settings":{"max_upload_file_size_in_bytes":5300000}}`
	const extensionsOnly = `,"privacy_and_security":{"blocked_attachment_extensions":["exe"]}`
	for name, configured := range map[string]string{"omitted": "", "extensions only": extensionsOnly} {
		t.Run(name, func(t *testing.T) {
			planned, err := server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{
				TypeName:         resourceType,
				PriorState:       upgraded.UpgradedState,
				Config:           &tfprotov6.DynamicValue{JSON: []byte("{" + email + configured + "}")},
				ProposedNewState: &tfprotov6.DynamicValue{JSON: []byte("{" + email + extensionsOnly + "}")},
			})
			require.NoError(t, err)
			require.Empty(t, planned.Diagnostics)
			value, err := planned.PlannedState.Unmarshal(schema.ValueType())
			require.NoError(t, err)
			var attrs, settings map[string]tftypes.Value
			require.NoError(t, value.As(&attrs))
			require.NoError(t, attrs["privacy_and_security"].As(&settings))
			require.True(t, settings["blocked_attachment_extensions"].Equal(privacy["blocked_attachment_extensions"]))
			for _, key := range newKeys {
				require.False(t, settings[key].IsKnown(), key)
			}
		})
	}
}

func TestUnitTestEnvironmentSettingsResource_InvalidMIME(t *testing.T) {
	server, err := mocks.TestUnitTestProtoV6ProviderFactories["powerplatform"]()
	require.NoError(t, err)
	for _, mime := range []string{"text/xml\u00a0", "\vtext/xml", "text/xml\u0085", "te\u2003xt/xml", "text/\x01xml", "text/xml\x7f"} {
		t.Run(fmt.Sprintf("%q", mime), func(t *testing.T) {
			raw, err := json.Marshal(mime)
			require.NoError(t, err)
			config := fmt.Sprintf(`{"environment_id":"00000000-0000-0000-0000-000000000001","privacy_and_security":{"blocked_mime_types":[%s]}}`, raw)
			result, err := server.ValidateResourceConfig(t.Context(), &tfprotov6.ValidateResourceConfigRequest{
				TypeName: "powerplatform_environment_settings",
				Config:   &tfprotov6.DynamicValue{JSON: []byte(config)},
			})
			require.NoError(t, err)
			require.NotEmpty(t, result.Diagnostics)
			require.Contains(t, result.Diagnostics[0].Detail, "Specify one MIME type")
		})
	}
}

func TestUnitTestEnvironmentSettingsResource_PrivacyAndSecurity(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	mock := registerStandardEnvironmentSettingsResponders(t)
	delete(mock.organization, "iscontentsecuritypolicyenabledforcanvas")
	mock.organization["reportscripterrors"] = float64(99)

	const address = "powerplatform_environment_settings.settings"
	const prefix = "privacy_and_security."
	config := func(privacy string) string {
		return fmt.Sprintf(`
resource "powerplatform_environment_settings" "settings" {
  environment_id = "00000000-0000-0000-0000-000000000001"
  privacy_and_security = { %s }
}
data "powerplatform_environment_settings" "read" {
  environment_id = powerplatform_environment_settings.settings.environment_id
  depends_on = [powerplatform_environment_settings.settings]
}`, privacy)
	}
	const full = `
    blocked_mime_types = ["application/javascript", "text/xml"]
    enable_content_security_policy = true
    enable_content_security_policy_for_canvas = true
    report_script_errors = "NeverSend"
    ip_based_storage_access_signature_mode = "IpBindingOrIpFirewall"
  `
	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config(`blocked_mime_types = ["text/xml;text/plain"]`), ExpectError: regexp.MustCompile(`Specify\s+one\s+MIME\s+type`)},
			{Config: config(`report_script_errors = "BadChoice"`), ExpectError: regexp.MustCompile("NoPreference")},
			{Config: config(`ip_based_storage_access_signature_mode = "BadMode"`), ExpectError: regexp.MustCompile("IpBindingOnly")},
			{Config: config(`blocked_attachment_extensions = ["exe"]`), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr(address, prefix+"enable_content_security_policy_for_canvas"),
				resource.TestCheckNoResourceAttr(address, prefix+"report_script_errors"),
			)},
			{ResourceName: address, ImportState: true, ImportStateVerify: true},
			{Config: config(`blocked_attachment_extensions = ["js"]`)},
			{Config: config(full), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, prefix+"blocked_mime_types.#", "2"),
				resource.TestCheckTypeSetElemAttr(address, prefix+"blocked_mime_types.*", "text/xml"),
				resource.TestCheckResourceAttr(address, prefix+"enable_content_security_policy", "true"),
				resource.TestCheckResourceAttr(address, prefix+"enable_content_security_policy_for_canvas", "true"),
				resource.TestCheckResourceAttr(address, prefix+"report_script_errors", "NeverSend"),
				resource.TestCheckResourceAttr(address, prefix+"ip_based_storage_access_signature_mode", "IpBindingOrIpFirewall"),
				resource.TestCheckResourceAttrPair("data.powerplatform_environment_settings.read", prefix+"blocked_mime_types.#", address, prefix+"blocked_mime_types.#"),
				resource.TestCheckResourceAttrPair("data.powerplatform_environment_settings.read", prefix+"enable_content_security_policy", address, prefix+"enable_content_security_policy"),
				resource.TestCheckResourceAttrPair("data.powerplatform_environment_settings.read", prefix+"enable_content_security_policy_for_canvas", address, prefix+"enable_content_security_policy_for_canvas"),
				resource.TestCheckResourceAttrPair("data.powerplatform_environment_settings.read", prefix+"report_script_errors", address, prefix+"report_script_errors"),
				resource.TestCheckResourceAttrPair("data.powerplatform_environment_settings.read", prefix+"ip_based_storage_access_signature_mode", address, prefix+"ip_based_storage_access_signature_mode"),
			)},
			{PreConfig: func() { mock.organization["reportscripterrors"] = float64(1) }, Config: config(full)},
			{Config: config(`
    blocked_mime_types = []
    enable_content_security_policy = false
    enable_content_security_policy_for_canvas = false
    report_script_errors = "NoPreference"
    ip_based_storage_access_signature_mode = "IpBindingOnly"
  `)},
			{Config: config(`report_script_errors = "AutomaticallySend"`)},
			{Config: config(`
    enable_content_security_policy_for_canvas = true
    ip_based_storage_access_signature_mode = null
  `)},
			{Config: config(`ip_based_storage_access_signature_mode = "IpFirewallOnly"`)},
		},
	})
	fullPatch := map[string]any{
		"blockedmimetypes": "application/javascript;text/xml", "iscontentsecuritypolicyenabled": true,
		"iscontentsecuritypolicyenabledforcanvas": true, "reportscripterrors": float64(3), "ipbasedstorageaccesssignaturemode": float64(3),
	}
	want := []map[string]any{
		{"blockedattachments": "exe"}, {"blockedattachments": "js"}, fullPatch, fullPatch,
		{"blockedmimetypes": "", "iscontentsecuritypolicyenabled": false, "iscontentsecuritypolicyenabledforcanvas": false,
			"reportscripterrors": float64(0), "ipbasedstorageaccesssignaturemode": float64(0)},
		{"reportscripterrors": float64(2)},
		{"iscontentsecuritypolicyenabledforcanvas": true},
		{"ipbasedstorageaccesssignaturemode": float64(1)},
	}
	require.Equal(t, want, mock.privacyPatches)
}

func TestAccTestEnvironmentSettingsResource_StandardEnvironment_ProductUpdates(t *testing.T) {
	baseConfig := fmt.Sprintf(`
		resource "powerplatform_environment" "example_environment_settings" {
			display_name = "%s"
			location = "unitedstates"
			environment_type = "Sandbox"
			dataverse = {
				language_code = "1033"
				currency_code = "USD"
				security_group_id = "00000000-0000-0000-0000-000000000000"
			}
		}
		resource "time_sleep" "wait_for_dataverse" {
			create_duration = "120s"
			depends_on = [powerplatform_environment.example_environment_settings]
		}
	`, mocks.TestName())
	steps := []resource.TestStep{}
	for _, testCase := range []struct {
		enabled   bool
		security  string
		lifecycle string
	}{
		{enabled: false},
		{enabled: true, security: "security = null"},
		{enabled: false, security: "security = null", lifecycle: "lifecycle { ignore_changes = [product.security] }"},
	} {
		steps = append(steps, resource.TestStep{
			Config: baseConfig + fmt.Sprintf(`
				resource "powerplatform_environment_settings" "settings" {
					environment_id = powerplatform_environment.example_environment_settings.id
					depends_on = [time_sleep.wait_for_dataverse]
					product = {
						features = { enable_powerapps_maker_bot = %t }
						behavior_settings = { show_dashboard_cards_in_expanded_state = %t }
						%s
					}
					%s
				}`, testCase.enabled, testCase.enabled, testCase.security, testCase.lifecycle),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_powerapps_maker_bot", fmt.Sprint(testCase.enabled)),
				resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.behavior_settings.show_dashboard_cards_in_expanded_state", fmt.Sprint(testCase.enabled)),
			),
		})
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"time": {Source: "hashicorp/time"},
		},
		Steps: steps,
	})
}

func TestUnitTestEnvironmentSettingsResource_Validate_Create_Empty_Settings(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()

	var getOrgInx = 0

	httpmock.RegisterResponder("GET", `https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments/00000000-0000-0000-0000-000000000001?api-version=2023-06-01`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_Create_Empty_Settings/get_environment_00000000-0000-0000-0000-000000000001.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations`,
		func(req *http.Request) (*http.Response, error) {
			getOrgInx++
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File(fmt.Sprintf("tests/resources/Validate_Create_Empty_Settings/get_organisations_%d.json", getOrgInx)).String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/RetrieveSettingList()`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_Create_Empty_Settings/get_retrievesettinglist.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/RetrieveSettingList%28%29`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_Create_Empty_Settings/get_retrievesettinglist.json").String()), nil
		})

	httpmock.RegisterResponder("PATCH", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations%2843f51247-aee6-ee11-9048-000d3a688755%29`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusNoContent, ""), nil
		})

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
				  resource "powerplatform_environment_settings" "settings" {
					environment_id                         = "00000000-0000-0000-0000-000000000001"
				  }`,

				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_audit_enabled", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_read_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_user_access_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.log_retention_period_in_days", "-1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "email.email_settings.max_upload_file_size_in_bytes", "5242880"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.#", "96"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "js"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.plugin_trace_log_setting", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.behavior_settings.show_dashboard_cards_in_expanded_state", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.power_apps_component_framework_for_canvas_apps", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_application_user_access", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_microsoft_trusted_service_tags", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule_in_audit_mode", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.#", "0"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.#", "0"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.#", "0"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_access_to_session_transcripts_for_copilot_studio", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_prompts", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_cross_geo_share_data_with_viva_insights", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_share_data_with_viva_insights", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_preview_and_experimental_ai_models", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_transcript_recording_for_copilot_studio", "true"),
					resource.TestCheckNoResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_powerapps_maker_bot"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_answer_control", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_powered_chat", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_automatic_suggestions", "Default"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_smart_paste_and_file_suggestions", "Default"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_toolbar", "Default"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.natural_language_grid_and_view_search", "UserAsFeatureBecomesAvailable"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.allow_ai_to_generate_charts", "Auto"),
				),
			},
		},
	})
}

func TestAccTestEnvironmentSettingsResource_Validate_Create_Empty_Settings(t *testing.T) {
	resource.Test(t, resource.TestCase{
		IsUnitTest:               false,
		ProtoV6ProviderFactories: mocks.TestAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"time": {
				Source: "hashicorp/time",
			},
		},
		Steps: []resource.TestStep{
			{
				Config: `
					resource "powerplatform_environment" "example_environment_settings" {
						display_name      = "` + mocks.TestName() + `"
						location          = "unitedstates" 
						environment_type  = "Sandbox"
						dataverse = {
							language_code     = "1033"
							currency_code     = "USD"
							security_group_id = "00000000-0000-0000-0000-000000000000"
						}
					}

					resource "time_sleep" "wait_for_dataverse" {
						create_duration = "120s"

						depends_on = [powerplatform_environment.example_environment_settings]
					}

					resource "powerplatform_environment_settings" "settings" {
						environment_id                         = powerplatform_environment.example_environment_settings.id

						depends_on = [time_sleep.wait_for_dataverse]
					}`,

				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_audit_enabled", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_read_audit_enabled", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_user_access_audit_enabled", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.log_retention_period_in_days", "-1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "email.email_settings.max_upload_file_size_in_bytes", "5242880"),
					// The platform manages the default list of blocked extensions, so only assert that the attribute is populated.
					resource.TestCheckResourceAttrSet("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.#"),
					resource.TestCheckResourceAttrSet("powerplatform_environment_settings.settings", "privacy_and_security.blocked_mime_types.#"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.plugin_trace_log_setting", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.behavior_settings.show_dashboard_cards_in_expanded_state", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.power_apps_component_framework_for_canvas_apps", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_application_user_access", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_microsoft_trusted_service_tags", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule_in_audit_mode", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.#", "0"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.#", "0"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.#", "0"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_cookie_binding", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_access_to_session_transcripts_for_copilot_studio", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_prompts", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_cross_geo_share_data_with_viva_insights", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_share_data_with_viva_insights", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_preview_and_experimental_ai_models", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_transcript_recording_for_copilot_studio", "true"),
					resource.TestCheckNoResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_powerapps_maker_bot"),
				),
			},
		},
	})
}

func TestAccTestEnvironmentSettingsResource_Validate_Read(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"time": {
				Source: "hashicorp/time",
			},
		},
		Steps: []resource.TestStep{
			{
				Config: `
				resource "powerplatform_environment" "example_environment_settings" {
					display_name      = "` + mocks.TestName() + `"
					location          = "unitedstates" 
					environment_type  = "Sandbox"
					dataverse = {
						language_code     = "1033"
						currency_code     = "USD"
						security_group_id = "00000000-0000-0000-0000-000000000000"
					}
				}

				resource "powerplatform_managed_environment" "managed_environment" {
					environment_id                  = powerplatform_environment.example_environment_settings.id
					is_usage_insights_disabled      = true
					is_group_sharing_disabled       = true
					limit_sharing_mode              = "ExcludeSharingToSecurityGroups"
					max_limit_user_sharing          = 10
					solution_checker_mode           = "Warn"
					suppress_validation_emails      = true
					solution_checker_rule_overrides = toset(["meta-remove-dup-reg"])
				}

				resource "time_sleep" "wait_120_seconds" {
					depends_on = [powerplatform_managed_environment.managed_environment]
					create_duration = "120s"
				}
			
				resource "powerplatform_environment_settings" "settings" {
					depends_on = [time_sleep.wait_120_seconds]

					environment_id                         = powerplatform_environment.example_environment_settings.id
					audit_and_logs = {
						plugin_trace_log_setting = "All"
						audit_settings = {
						  is_audit_enabled             = true
						  is_user_access_audit_enabled = true
						  is_read_audit_enabled        = true
						}
					}
					email = {
						email_settings = {
						  max_upload_file_size_in_bytes = 100
						}
					  }
					  privacy_and_security = {
						blocked_attachment_extensions = toset(["exe", "dll", "ps1"])
					  }
					  product = {
						behavior_settings = {
						  show_dashboard_cards_in_expanded_state = true
						}
						features = {
						  power_apps_component_framework_for_canvas_apps = true
						  enable_access_to_session_transcripts_for_copilot_studio = true
						  enable_transcript_recording_for_copilot_studio = true
						  enable_ai_prompts = true
						  enable_copilot_studio_share_data_with_viva_insights = true
						  enable_copilot_studio_cross_geo_share_data_with_viva_insights = true
						  enable_preview_and_experimental_ai_models = true
						  enable_powerapps_maker_bot = true

						  enable_ai_powered_chat                       = "On"
						  ai_form_fill_automatic_suggestions            = "On"
						  ai_form_fill_smart_paste_and_file_suggestions = "On"
						  ai_form_fill_toolbar                          = "On"
						  natural_language_grid_and_view_search         = "AllUsers"
						  allow_ai_to_generate_charts                   = "On"

						}
						security = {
						  allow_application_user_access               = true
						  allow_microsoft_trusted_service_tags        = true
						  allowed_ip_range_for_firewall               = toset(["10.10.0.0/16", "192.168.0.0/24"])
						  allowed_service_tags_for_firewall           = toset(["ApiManagement", "AppService"])
						  enable_ip_based_firewall_rule               = true
						  enable_ip_based_firewall_rule_in_audit_mode = true
						  reverse_proxy_ip_addresses                  = toset(["10.10.1.1", "192.168.1.1"])
						  enable_ip_based_cookie_binding              = true
						}
					}
				  }`,

				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_read_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_user_access_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.log_retention_period_in_days", "-1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "email.email_settings.max_upload_file_size_in_bytes", "100"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.#", "3"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "exe"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "dll"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "ps1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.plugin_trace_log_setting", "All"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.behavior_settings.show_dashboard_cards_in_expanded_state", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.power_apps_component_framework_for_canvas_apps", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_application_user_access", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_microsoft_trusted_service_tags", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule_in_audit_mode", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.0", "10.10.0.0/16"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.1", "192.168.0.0/24"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.0", "ApiManagement"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.1", "AppService"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.0", "10.10.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.1", "192.168.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_cookie_binding", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_access_to_session_transcripts_for_copilot_studio", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_prompts", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_cross_geo_share_data_with_viva_insights", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_share_data_with_viva_insights", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_preview_and_experimental_ai_models", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_transcript_recording_for_copilot_studio", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_powerapps_maker_bot", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_powered_chat", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_automatic_suggestions", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_smart_paste_and_file_suggestions", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_toolbar", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.natural_language_grid_and_view_search", "AllUsers"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.allow_ai_to_generate_charts", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_access_to_session_transcripts_for_copilot_studio", "true"),
				),
			},
		},
	})
}

func TestAccTestEnvironmentSettingsResource_Validate_No_Dataverse(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
				resource "powerplatform_environment" "example_environment_settings" {
					display_name      = "` + mocks.TestName() + `"
					location          = "unitedstates" 
					environment_type  = "Sandbox"
				}
				  
				resource "powerplatform_environment_settings" "settings" {
					environment_id                         = powerplatform_environment.example_environment_settings.id
					audit_and_logs = {
						plugin_trace_log_setting = "All"
						audit_settings = {
						  is_audit_enabled             = true
						  is_user_access_audit_enabled = true
						  is_read_audit_enabled        = true
						}
					  }
					  email = {
						email_settings = {
						  max_upload_file_size_in_bytes = 100
						}
					  }
					  product = {
						behavior_settings = {
						  show_dashboard_cards_in_expanded_state = true
						}
						features = {
						  power_apps_component_framework_for_canvas_apps = true
						}
					  }

				  }`,
				ExpectError: regexp.MustCompile("No Dataverse exists in environment"),
				Check:       resource.ComposeAggregateTestCheckFunc(),
			},
		},
	})
}

func TestUnitTestEnvironmentSettingsResource_Validate_Read(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()

	var getOrgInx = 0

	httpmock.RegisterResponder("GET", `https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments/00000000-0000-0000-0000-000000000001?api-version=2023-06-01`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_Read/get_environment_00000000-0000-0000-0000-000000000001.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations`,
		func(req *http.Request) (*http.Response, error) {
			getOrgInx++
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File(fmt.Sprintf("tests/resources/Validate_Read/get_organisations_%d.json", getOrgInx)).String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/RetrieveSettingList()`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_Read/get_retrievesettinglist.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/RetrieveSettingList%28%29`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_Read/get_retrievesettinglist.json").String()), nil
		})

	httpmock.RegisterResponder("PATCH", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations%2843f51247-aee6-ee11-9048-000d3a688755%29`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusNoContent, ""), nil
		})

	httpmock.RegisterResponder("POST", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/SaveSettingValue%28%29`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusNoContent, ""), nil
		})

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
				  resource "powerplatform_environment_settings" "settings" {
					environment_id                         = "00000000-0000-0000-0000-000000000001"
					audit_and_logs = {
						plugin_trace_log_setting = "All"
						audit_settings = {
						  is_audit_enabled             = true
						  is_user_access_audit_enabled = true
						  is_read_audit_enabled        = true
						}
					  }
					  email = {
						email_settings = {
						  max_upload_file_size_in_bytes = 100
						}
					  }
					  privacy_and_security = {
						blocked_attachment_extensions = toset(["exe", "dll", "ps1"])
					  }
					  product = {
						behavior_settings = {
						  show_dashboard_cards_in_expanded_state = true
						}
						features = {
						  power_apps_component_framework_for_canvas_apps = false
						  enable_access_to_session_transcripts_for_copilot_studio = true
						  enable_transcript_recording_for_copilot_studio = true
						  enable_ai_prompts = true
						  enable_copilot_studio_share_data_with_viva_insights = false
						  enable_copilot_studio_cross_geo_share_data_with_viva_insights = false
						  enable_preview_and_experimental_ai_models = true
						  enable_copilot_answer_control = false
						  enable_powerapps_maker_bot = false
						  enable_ai_powered_chat = "Off"
						  ai_form_fill_automatic_suggestions = "Off"
						  ai_form_fill_smart_paste_and_file_suggestions = "Off"
						  ai_form_fill_toolbar = "Off"
						  natural_language_grid_and_view_search = "NoOne"
						  allow_ai_to_generate_charts = "Off"
						}
						security = {
						  allow_application_user_access               = true
						  allow_microsoft_trusted_service_tags        = true
						  allowed_ip_range_for_firewall               = toset(["10.10.0.0/16", "192.168.0.0/24"])
						  allowed_service_tags_for_firewall           = toset(["ApiManagement", "AppService"])
						  enable_ip_based_firewall_rule               = true
						  enable_ip_based_firewall_rule_in_audit_mode = true
						  reverse_proxy_ip_addresses                  = toset(["10.10.1.1", "192.168.1.1"])
						  enable_ip_based_cookie_binding              = true
						}
					  }
				  }`,

				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_read_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_user_access_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.log_retention_period_in_days", "-1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "email.email_settings.max_upload_file_size_in_bytes", "100"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.#", "3"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "exe"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "dll"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "ps1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.plugin_trace_log_setting", "All"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.behavior_settings.show_dashboard_cards_in_expanded_state", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_application_user_access", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_microsoft_trusted_service_tags", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule_in_audit_mode", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.0", "10.10.0.0/16"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.1", "192.168.0.0/24"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.0", "ApiManagement"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.1", "AppService"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.0", "10.10.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.1", "192.168.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_cookie_binding", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.power_apps_component_framework_for_canvas_apps", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_access_to_session_transcripts_for_copilot_studio", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_prompts", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_cross_geo_share_data_with_viva_insights", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_share_data_with_viva_insights", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_preview_and_experimental_ai_models", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_transcript_recording_for_copilot_studio", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_powerapps_maker_bot", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_answer_control", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_powered_chat", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_automatic_suggestions", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_smart_paste_and_file_suggestions", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_toolbar", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.natural_language_grid_and_view_search", "NoOne"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.allow_ai_to_generate_charts", "Off"),
				),
			},
		},
	})
}

func TestUnitTestEnvironmentSettingsResource_Validate_No_Dataverse(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()

	mocks.ActivateEnvironmentHttpMocks()

	var getOrgInx = 0

	httpmock.RegisterResponder("GET", `https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments/00000000-0000-0000-0000-000000000001?api-version=2023-06-01`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_No_Dataverse/get_environment_00000000-0000-0000-0000-000000000001.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations`,
		func(req *http.Request) (*http.Response, error) {
			getOrgInx++
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File(fmt.Sprintf("tests/resources/Validate_No_Dataverse/get_organisations_%d.json", getOrgInx)).String()), nil
		})

	httpmock.RegisterResponder("PATCH", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations%2843f51247-aee6-ee11-9048-000d3a688755%29`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusNoContent, ""), nil
		})

	httpmock.RegisterResponder("DELETE", `=~^https://api\.bap\.microsoft\.com/providers/Microsoft\.BusinessAppPlatform/scopes/admin/environments/([\d-]+)\z`,
		func(req *http.Request) (*http.Response, error) {
			resp := httpmock.NewStringResponse(http.StatusAccepted, "")
			resp.Header.Add("Location", "https://europe.api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/lifecycleOperations/00000000-0000-0000-0000-000000000001?api-version=2023-06-01")
			return resp, nil
		})

	httpmock.RegisterResponder("GET", "https://europe.api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/lifecycleOperations/00000000-0000-0000-0000-000000000001?api-version=2023-06-01",
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_No_Dataverse/get_lifecycle_delete.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `=~^https://api\.bap\.microsoft\.com/providers/Microsoft\.BusinessAppPlatform/scopes/admin/environments/([\d-]+)\z`,
		func(req *http.Request) (*http.Response, error) {
			id := httpmock.MustGetSubmatch(req, 1)
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File(fmt.Sprintf("tests/resources/Validate_No_Dataverse/get_environment_%s.json", id)).String()), nil
		})

	httpmock.RegisterResponder("GET", "https://europe.api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/lifecycleOperations/b03e1e6d-73db-4367-90e1-2e378bf7e2fc?api-version=2023-06-01",
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_No_Dataverse/get_lifecycle.json").String()), nil
		})

	httpmock.RegisterResponder("POST", "https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/environments?api-version=2023-06-01",
		func(req *http.Request) (*http.Response, error) {
			resp := httpmock.NewStringResponse(http.StatusAccepted, "")
			resp.Header.Add("Location", "https://europe.api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/lifecycleOperations/b03e1e6d-73db-4367-90e1-2e378bf7e2fc?api-version=2023-06-01")
			return resp, nil
		})

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
				  resource "powerplatform_environment" "env" {
					display_name                              = "displayname"
					location                                  = "europe"
					environment_type                          = "Sandbox"
				  }

				  resource "powerplatform_environment_settings" "settings" {
					environment_id                         = "00000000-0000-0000-0000-000000000001"
					audit_and_logs = {
						plugin_trace_log_setting = "All"
						audit_settings = {
						  is_audit_enabled             = true
						  is_user_access_audit_enabled = true
						  is_read_audit_enabled        = true
						}
					  }
					  email = {
						email_settings = {
						  max_upload_file_size_in_bytes = 100
						}
					  }
					  product = {
						behavior_settings = {
						  show_dashboard_cards_in_expanded_state = true
						}
						features = {
						  power_apps_component_framework_for_canvas_apps = false
						  enable_access_to_session_transcripts_for_copilot_studio = true
						  enable_transcript_recording_for_copilot_studio = true
						  enable_ai_prompts = true
						  enable_copilot_studio_share_data_with_viva_insights = false
						  enable_copilot_studio_cross_geo_share_data_with_viva_insights = false
						  enable_preview_and_experimental_ai_models = true
						  enable_copilot_answer_control = false
						  enable_powerapps_maker_bot = false
						  enable_ai_powered_chat = "Off"
						  ai_form_fill_automatic_suggestions = "Off"
						  ai_form_fill_smart_paste_and_file_suggestions = "Off"
						  ai_form_fill_toolbar = "Off"
						  natural_language_grid_and_view_search = "NoOne"
						  allow_ai_to_generate_charts = "Off"
						}
					  }
				  }`,
				ExpectError: regexp.MustCompile("No Dataverse exists in environment '00000000-0000-0000-0000-000000000001'"),
				Check:       resource.ComposeAggregateTestCheckFunc(),
			},
		},
	})
}

func TestUnitTestEnvironmentSettingsResource_Validate_Invalid_CopilotStudio_VivaInsights_Configuration(t *testing.T) {
	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
				  resource "powerplatform_environment_settings" "settings" {
					environment_id = "00000000-0000-0000-0000-000000000001"
					product = {
					  features = {
						enable_copilot_studio_share_data_with_viva_insights           = false
						enable_copilot_studio_cross_geo_share_data_with_viva_insights = true
					  }
					}
				  }`,
				ExpectError: regexp.MustCompile("Invalid Copilot Studio Viva Insights configuration"),
			},
		},
	})
}

func TestUnitTestEnvironmentSettingsResource_Validate_Update(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()

	mocks.ActivateEnvironmentHttpMocks()

	var getOrgInx = 0
	var testStep = 1

	httpmock.RegisterResponder("GET", `https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments/00000000-0000-0000-0000-000000000001?api-version=2023-06-01`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_Update/get_environment_00000000-0000-0000-0000-000000000001.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations`,
		func(req *http.Request) (*http.Response, error) {
			getOrgInx++
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File(fmt.Sprintf("tests/resources/Validate_Update/get_organisations_%d.json", getOrgInx)).String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/RetrieveSettingList\(\)?`,
		func(req *http.Request) (*http.Response, error) {
			var file string
			if testStep == 1 {
				file = "tests/resources/Validate_Update/get_retrievesettinglist_step1.json"
			} else {
				file = "tests/resources/Validate_Update/get_retrievesettinglist_step2.json"
			}
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File(file).String()), nil
		})
	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/RetrieveSettingList%28%29`,
		func(req *http.Request) (*http.Response, error) {
			var file string
			if testStep == 1 {
				file = "tests/resources/Validate_Update/get_retrievesettinglist_step1.json"
			} else {
				file = "tests/resources/Validate_Update/get_retrievesettinglist_step2.json"
			}
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File(file).String()), nil
		})

	httpmock.RegisterResponder("PATCH", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations%2843f51247-aee6-ee11-9048-000d3a688755%29`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusNoContent, ""), nil
		})

	httpmock.RegisterResponder("POST", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/SaveSettingValue%28%29`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusNoContent, ""), nil
		})

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
				  resource "powerplatform_environment_settings" "settings" {
					environment_id                         = "00000000-0000-0000-0000-000000000001"
					audit_and_logs = {
						plugin_trace_log_setting = "All"
						audit_settings = {
						  is_audit_enabled             = true
						  is_user_access_audit_enabled = true
						  is_read_audit_enabled        = true
						}
					  }
					  email = {
						email_settings = {
						  max_upload_file_size_in_bytes = 100
						}
					  }
					  privacy_and_security = {
						blocked_attachment_extensions = toset(["exe", "dll", "ps1"])
					  }
					  product = {
						behavior_settings = {
						  show_dashboard_cards_in_expanded_state = true
						}
						features = {
						  power_apps_component_framework_for_canvas_apps = false
						  enable_access_to_session_transcripts_for_copilot_studio = true
						  enable_transcript_recording_for_copilot_studio = true
						  enable_ai_prompts = true
						  enable_copilot_studio_share_data_with_viva_insights = false
						  enable_copilot_studio_cross_geo_share_data_with_viva_insights = false
						  enable_preview_and_experimental_ai_models = true
						  enable_copilot_answer_control = false
						  enable_powerapps_maker_bot = false
						  enable_ai_powered_chat = "Off"
						  ai_form_fill_automatic_suggestions = "Off"
						  ai_form_fill_smart_paste_and_file_suggestions = "Off"
						  ai_form_fill_toolbar = "Off"
						  natural_language_grid_and_view_search = "NoOne"
						  allow_ai_to_generate_charts = "Off"
						}
						security = {
						  allow_application_user_access               = true
						  allow_microsoft_trusted_service_tags        = true
						  allowed_ip_range_for_firewall               = toset(["10.10.0.0/16", "192.168.0.0/24"])
						  allowed_service_tags_for_firewall           = toset(["ApiManagement", "AppService"])
						  enable_ip_based_firewall_rule               = true
						  enable_ip_based_firewall_rule_in_audit_mode = true
						  reverse_proxy_ip_addresses                  = toset(["10.10.1.1", "192.168.1.1"])
						  enable_ip_based_cookie_binding              = true
						}
					  }
				  }`,

				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_read_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_user_access_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.log_retention_period_in_days", "-1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "email.email_settings.max_upload_file_size_in_bytes", "100"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.#", "3"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "exe"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "dll"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "ps1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.plugin_trace_log_setting", "All"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.behavior_settings.show_dashboard_cards_in_expanded_state", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_application_user_access", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_microsoft_trusted_service_tags", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule_in_audit_mode", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.0", "10.10.0.0/16"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.1", "192.168.0.0/24"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.0", "ApiManagement"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.1", "AppService"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.0", "10.10.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.1", "192.168.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_cookie_binding", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.power_apps_component_framework_for_canvas_apps", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_access_to_session_transcripts_for_copilot_studio", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_prompts", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_cross_geo_share_data_with_viva_insights", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_share_data_with_viva_insights", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_preview_and_experimental_ai_models", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_transcript_recording_for_copilot_studio", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_powerapps_maker_bot", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_answer_control", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_powered_chat", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_automatic_suggestions", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_smart_paste_and_file_suggestions", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_toolbar", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.natural_language_grid_and_view_search", "NoOne"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.allow_ai_to_generate_charts", "Off"),
				),
			},
			{
				PreConfig: func() { testStep = 2 },
				Config: `
				  resource "powerplatform_environment_settings" "settings" {
					environment_id                         = "00000000-0000-0000-0000-000000000001"
					audit_and_logs = {
						plugin_trace_log_setting = "All"
						audit_settings = {
						  is_audit_enabled             = true
						  is_user_access_audit_enabled = true
						  is_read_audit_enabled        = true
						}
					  }
					  email = {
						email_settings = {
						  max_upload_file_size_in_bytes = 100
						}
					  }
					  privacy_and_security = {
						blocked_attachment_extensions = toset(["exe", "dll", "ps1"])
					  }
					  product = {
						behavior_settings = {
						  show_dashboard_cards_in_expanded_state = true
						}
						features = {
						  power_apps_component_framework_for_canvas_apps = true
						  enable_access_to_session_transcripts_for_copilot_studio = false
						  enable_transcript_recording_for_copilot_studio = false
						  enable_ai_prompts = false
						  enable_copilot_studio_share_data_with_viva_insights = true
						  enable_copilot_studio_cross_geo_share_data_with_viva_insights = true
						  enable_preview_and_experimental_ai_models = false
						  enable_copilot_answer_control = true
						  enable_powerapps_maker_bot = true
						  enable_ai_powered_chat = "On"
						  ai_form_fill_automatic_suggestions = "On"
						  ai_form_fill_smart_paste_and_file_suggestions = "On"
						  ai_form_fill_toolbar = "On"
						  natural_language_grid_and_view_search = "AllUsers"
						  allow_ai_to_generate_charts = "On"
						}
						security = {
						  allow_application_user_access               = true
						  allow_microsoft_trusted_service_tags        = true
						  allowed_ip_range_for_firewall               = toset(["10.10.0.0/16", "192.168.0.0/24"])
						  allowed_service_tags_for_firewall           = toset(["ApiManagement", "AppService"])
						  enable_ip_based_firewall_rule               = true
						  enable_ip_based_firewall_rule_in_audit_mode = true
						  reverse_proxy_ip_addresses                  = toset(["10.10.1.1", "192.168.1.1"])
						  enable_ip_based_cookie_binding              = true
						}
					  }
				  }`,

				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_read_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_user_access_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.log_retention_period_in_days", "-1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "email.email_settings.max_upload_file_size_in_bytes", "100"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.#", "3"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "exe"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "dll"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "ps1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.plugin_trace_log_setting", "All"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.behavior_settings.show_dashboard_cards_in_expanded_state", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_application_user_access", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_microsoft_trusted_service_tags", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule_in_audit_mode", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.0", "10.10.0.0/16"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.1", "192.168.0.0/24"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.0", "ApiManagement"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.1", "AppService"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.0", "10.10.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.1", "192.168.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_cookie_binding", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.power_apps_component_framework_for_canvas_apps", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_access_to_session_transcripts_for_copilot_studio", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_prompts", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_cross_geo_share_data_with_viva_insights", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_share_data_with_viva_insights", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_preview_and_experimental_ai_models", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_transcript_recording_for_copilot_studio", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_powerapps_maker_bot", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_answer_control", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_powered_chat", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_automatic_suggestions", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_smart_paste_and_file_suggestions", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_toolbar", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.natural_language_grid_and_view_search", "AllUsers"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.allow_ai_to_generate_charts", "On"),
				),
			},
		},
	})
}

func TestAccTestEnvironmentSettingsResource_Validate_Update(t *testing.T) {
	t.Skip("Skipping until we can control environment creation in multi test runs")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"time": {
				Source: "hashicorp/time",
			},
		},
		Steps: []resource.TestStep{
			{
				Config: `
				resource "powerplatform_environment" "example_environment_settings" {
					display_name      = "` + mocks.TestName() + `"
					location          = "unitedstates" 
					environment_type  = "Sandbox"
					dataverse = {
						language_code     = "1033"
						currency_code     = "USD"
						security_group_id = "00000000-0000-0000-0000-000000000000"
					}
				}

				resource "powerplatform_managed_environment" "managed_environment" {
					environment_id                  = powerplatform_environment.example_environment_settings.id
					is_usage_insights_disabled      = true
					is_group_sharing_disabled       = true
					limit_sharing_mode              = "ExcludeSharingToSecurityGroups"
					max_limit_user_sharing          = 10
					solution_checker_mode           = "Warn"
					suppress_validation_emails      = true
					solution_checker_rule_overrides = toset(["meta-remove-dup-reg"])
				}

				resource "time_sleep" "wait_120_seconds" {
					depends_on = [powerplatform_managed_environment.managed_environment]
					create_duration = "120s"
				}

				resource "powerplatform_environment_settings" "settings" {
					depends_on = [time_sleep.wait_120_seconds]    
					environment_id                         = powerplatform_environment.example_environment_settings.id
					
					audit_and_logs = {
						plugin_trace_log_setting = "All"
						audit_settings = {
						  is_audit_enabled             = true
						  is_user_access_audit_enabled = true
						  is_read_audit_enabled        = true
						}
					  }
					  email = {
						email_settings = {
						  max_upload_file_size_in_bytes = 100
						}
					  }
					  privacy_and_security = {
						blocked_attachment_extensions = toset(["exe", "dll", "ps1"])
					  }
					  product = {
						behavior_settings = {
						  show_dashboard_cards_in_expanded_state = true
						}
						features = {
						  power_apps_component_framework_for_canvas_apps = false
						  enable_access_to_session_transcripts_for_copilot_studio = true
						  enable_transcript_recording_for_copilot_studio = true
						  enable_ai_prompts = true
						  enable_copilot_studio_share_data_with_viva_insights = false
						  enable_copilot_studio_cross_geo_share_data_with_viva_insights = false
						  enable_preview_and_experimental_ai_models = true
						  enable_copilot_answer_control = false
						  enable_powerapps_maker_bot = false
						  enable_ai_powered_chat = "Off"
						  ai_form_fill_automatic_suggestions = "Off"
						  ai_form_fill_smart_paste_and_file_suggestions = "Off"
						  ai_form_fill_toolbar = "Off"
						  natural_language_grid_and_view_search = "NoOne"
						  allow_ai_to_generate_charts = "Off"
						}
						security = {
						  allow_application_user_access               = true
						  allow_microsoft_trusted_service_tags        = true
						  allowed_ip_range_for_firewall               = toset(["10.10.0.0/16", "192.168.0.0/24"])
						  allowed_service_tags_for_firewall           = toset(["ApiManagement", "AppService"])
						  enable_ip_based_firewall_rule               = true
						  enable_ip_based_firewall_rule_in_audit_mode = true
						  reverse_proxy_ip_addresses                  = toset(["10.10.1.1", "192.168.1.1"])
						  enable_ip_based_cookie_binding              = true
						}
					  }
				  }`,

				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_read_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_user_access_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.log_retention_period_in_days", "-1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "email.email_settings.max_upload_file_size_in_bytes", "100"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.#", "3"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "exe"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "dll"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "ps1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.plugin_trace_log_setting", "All"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.behavior_settings.show_dashboard_cards_in_expanded_state", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_application_user_access", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_microsoft_trusted_service_tags", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule_in_audit_mode", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.0", "10.10.0.0/16"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.1", "192.168.0.0/24"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.0", "ApiManagement"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.1", "AppService"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.0", "10.10.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.1", "192.168.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_cookie_binding", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.power_apps_component_framework_for_canvas_apps", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_access_to_session_transcripts_for_copilot_studio", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_prompts", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_cross_geo_share_data_with_viva_insights", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_share_data_with_viva_insights", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_preview_and_experimental_ai_models", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_transcript_recording_for_copilot_studio", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_powerapps_maker_bot", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_answer_control", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_powered_chat", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_automatic_suggestions", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_smart_paste_and_file_suggestions", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_toolbar", "Off"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.natural_language_grid_and_view_search", "NoOne"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.allow_ai_to_generate_charts", "Off"),
				),
			},
			{
				Config: `
				resource "powerplatform_environment" "example_environment_settings" {
					display_name      = "` + mocks.TestName() + `"
					location          = "unitedstates" 
					environment_type  = "Sandbox"
					dataverse = {
						language_code     = "1033"
						currency_code     = "USD"
						security_group_id = "00000000-0000-0000-0000-000000000000"
					}
				}

				resource "powerplatform_managed_environment" "managed_environment" {
					environment_id                  = powerplatform_environment.example_environment_settings.id
					is_usage_insights_disabled      = true
					is_group_sharing_disabled       = true
					limit_sharing_mode              = "ExcludeSharingToSecurityGroups"
					max_limit_user_sharing          = 10
					solution_checker_mode           = "Warn"
					suppress_validation_emails      = true
					solution_checker_rule_overrides = toset(["meta-remove-dup-reg"])
				}

				resource "time_sleep" "wait_120_seconds" {
					depends_on = [powerplatform_managed_environment.managed_environment]
					create_duration = "120s"
				}

				resource "powerplatform_environment_settings" "settings" {
					depends_on = [time_sleep.wait_120_seconds]    
					environment_id                         = powerplatform_environment.example_environment_settings.id
					audit_and_logs = {
						plugin_trace_log_setting = "All"
						audit_settings = {
						  is_audit_enabled             = true
						  is_user_access_audit_enabled = true
						  is_read_audit_enabled        = true
						}
					  }
					  email = {
						email_settings = {
						  max_upload_file_size_in_bytes = 100
						}
					  }
					  privacy_and_security = {
						blocked_attachment_extensions = toset(["exe", "dll", "ps1"])
					  }
					  product = {
						behavior_settings = {
						  show_dashboard_cards_in_expanded_state = true
						}
						features = {
						  power_apps_component_framework_for_canvas_apps = true
						  enable_access_to_session_transcripts_for_copilot_studio = false
						  enable_transcript_recording_for_copilot_studio = false
						  enable_ai_prompts = false
						  enable_copilot_studio_share_data_with_viva_insights = true
						  enable_copilot_studio_cross_geo_share_data_with_viva_insights = true
						  enable_preview_and_experimental_ai_models = false
						  enable_copilot_answer_control = true
						  enable_powerapps_maker_bot = true
						  enable_ai_powered_chat = "On"
						  ai_form_fill_automatic_suggestions = "On"
						  ai_form_fill_smart_paste_and_file_suggestions = "On"
						  ai_form_fill_toolbar = "On"
						  natural_language_grid_and_view_search = "AllUsers"
						  allow_ai_to_generate_charts = "On"
						}
						security = {
						  allow_application_user_access               = true
						  allow_microsoft_trusted_service_tags        = true
						  allowed_ip_range_for_firewall               = toset(["10.10.0.0/16", "192.168.0.0/24"])
						  allowed_service_tags_for_firewall           = toset(["ApiManagement", "AppService"])
						  enable_ip_based_firewall_rule               = true
						  enable_ip_based_firewall_rule_in_audit_mode = true
						  reverse_proxy_ip_addresses                  = toset(["10.10.1.1", "192.168.1.1"])
						  enable_ip_based_cookie_binding              = true
						}
					  }
				  }`,

				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_read_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.is_user_access_audit_enabled", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.audit_settings.log_retention_period_in_days", "-1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "email.email_settings.max_upload_file_size_in_bytes", "100"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.#", "3"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "exe"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "dll"),
					resource.TestCheckTypeSetElemAttr("powerplatform_environment_settings.settings", "privacy_and_security.blocked_attachment_extensions.*", "ps1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "audit_and_logs.plugin_trace_log_setting", "All"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.behavior_settings.show_dashboard_cards_in_expanded_state", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_application_user_access", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allow_microsoft_trusted_service_tags", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_firewall_rule_in_audit_mode", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.0", "10.10.0.0/16"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_ip_range_for_firewall.1", "192.168.0.0/24"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.0", "ApiManagement"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.allowed_service_tags_for_firewall.1", "AppService"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.#", "2"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.0", "10.10.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.reverse_proxy_ip_addresses.1", "192.168.1.1"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.security.enable_ip_based_cookie_binding", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.power_apps_component_framework_for_canvas_apps", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_access_to_session_transcripts_for_copilot_studio", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_prompts", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_cross_geo_share_data_with_viva_insights", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_studio_share_data_with_viva_insights", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_preview_and_experimental_ai_models", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_transcript_recording_for_copilot_studio", "false"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_powerapps_maker_bot", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_copilot_answer_control", "true"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.enable_ai_powered_chat", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_automatic_suggestions", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_smart_paste_and_file_suggestions", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.ai_form_fill_toolbar", "On"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.natural_language_grid_and_view_search", "AllUsers"),
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "product.features.allow_ai_to_generate_charts", "On"),
				),
			},
		},
	})
}

func TestUnitTestEnvironmentSettingsResource_Validate_Read_ParentDeleted(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()

	var envCallCount = 0
	var getOrgInx = 0

	// Step 1 (Create + Read) calls getEnvironment several times. Allow a generous buffer
	// before switching to 404 so step 2's RefreshState receives the 404.
	httpmock.RegisterResponder("GET", `https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments/00000000-0000-0000-0000-000000000001?api-version=2023-06-01`,
		func(req *http.Request) (*http.Response, error) {
			envCallCount++
			if envCallCount <= 10 {
				return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_Create_Empty_Settings/get_environment_00000000-0000-0000-0000-000000000001.json").String()), nil
			}
			return httpmock.NewStringResponse(http.StatusNotFound, httpmock.File("tests/resources/Validate_Read_ParentDeleted/get_environment_00000000-0000-0000-0000-000000000001.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations`,
		func(req *http.Request) (*http.Response, error) {
			getOrgInx++
			idx := getOrgInx
			if idx > 3 {
				idx = 3
			}
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File(fmt.Sprintf("tests/resources/Validate_Create_Empty_Settings/get_organisations_%d.json", idx)).String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/RetrieveSettingList()`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_Create_Empty_Settings/get_retrievesettinglist.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/RetrieveSettingList%28%29`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resources/Validate_Create_Empty_Settings/get_retrievesettinglist.json").String()), nil
		})

	httpmock.RegisterResponder("PATCH", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.0/organizations%2843f51247-aee6-ee11-9048-000d3a688755%29`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusNoContent, ""), nil
		})

	resource.Test(t, resource.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Step 1: Create the resource successfully
				Config: `
				  resource "powerplatform_environment_settings" "settings" {
					environment_id = "00000000-0000-0000-0000-000000000001"
				  }`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("powerplatform_environment_settings.settings", "environment_id", "00000000-0000-0000-0000-000000000001"),
				),
			},
			{
				// Step 2: Refresh when the parent environment has been deleted out-of-band.
				// The resource should be silently removed from state (no error).
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}
