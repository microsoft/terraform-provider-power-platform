// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package languages

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/config"
	"github.com/stretchr/testify/require"
)

const adminAPI = "https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/"

func TestUnitEnvironmentLanguageResource_MissingMacroRegion(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	const fixtures = "../environment/tests/resource/Validate_Create_Macro_Region/"
	const env = "00000000-0000-0000-0000-000000000001"
	const list = adminAPI + "scopes/admin/environments"
	httpmock.RegisterResponder("GET", list+"/"+env, httpmock.NewStringResponder(200, httpmock.File(fixtures+"get_environment_macro_region_omitted.json").String()))
	httpmock.RegisterResponder("GET", adminAPI+"locations", httpmock.NewStringResponder(200, httpmock.File(fixtures+"get_locations.json").String()))
	httpmock.RegisterResponder("GET", list, httpmock.NewStringResponder(200, httpmock.File("../environment/tests/datasource/Validate_Read_Macro_Region/get_environments.json").String()))
	httpmock.RegisterResponder("GET", adminAPI+"locations/eu-efta/environmentLanguages", httpmock.NewStringResponder(200, `{"value":[{"properties":{"localeId":1031}}]}`))
	httpmock.RegisterResponder("GET", "https://"+env+".crm4.dynamics.com/api/data/v9.2/RetrieveProvisionedLanguages%28%29", httpmock.NewStringResponder(200, `{"RetrieveProvisionedLanguages":[1033,1031]}`))
	require.NoError(t, provision(t.Context(), env, 1031, true))

	// The datacenter alone cannot disambiguate overlapping macro regions.
	httpmock.RegisterResponder("GET", list, httpmock.NewStringResponder(200, `{"value":[{"name":"other","location":"switzerland","macroRegion":"emea"}]}`))
	require.ErrorContains(t, provision(t.Context(), env, 1031, true), "macro region")
}

func TestUnitEnvironmentLanguageResource_PreviousJobFailure(t *testing.T) {
	for _, status := range []int{31, 32} {
		for _, origin := range []string{"same", "other", "external", "unknown"} {
			t.Run(fmt.Sprintf("%s-%d", origin, status), func(t *testing.T) {
				httpmock.Activate()
				defer httpmock.DeactivateAndReset()
				env, base := provisionFixture()
				post := base + "ProvisionLanguageAsync"
				if origin == "unknown" {
					httpmock.RegisterResponder("POST", post, httpmock.NewStringResponder(499, "{}"))
					require.Error(t, provision(t.Context(), env, 1031, false))
				} else if origin != "external" {
					httpmock.RegisterResponder("POST", post, httpmock.NewStringResponder(202, `{"AsyncOperationId":"`+firstJob+`"}`))
					require.NoError(t, provision(t.Context(), env, 1031, false))
				}
				if origin == "external" || origin == "unknown" {
					httpmock.RegisterResponder("GET", base+"asyncoperations", httpmock.NewStringResponder(200, `{"value":[{"asyncoperationid":"`+firstJob+`"}]}`).Then(httpmock.NewStringResponder(200, `{"value":[]}`)))
				}
				httpmock.RegisterResponder("GET", base+"asyncoperations%28"+firstJob+"%29", httpmock.NewStringResponder(200, fmt.Sprintf(`{"statecode":3,"statuscode":%d}`, status)))
				writes := 0
				httpmock.RegisterResponder("POST", post, func(*http.Request) (*http.Response, error) {
					writes++
					return httpmock.NewStringResponse(202, `{"AsyncOperationId":"`+secondJob+`"}`), nil
				})
				httpmock.RegisterResponder("GET", base+"asyncoperations%28"+secondJob+"%29", func(*http.Request) (*http.Response, error) {
					httpmock.RegisterResponder("GET", base+"RetrieveProvisionedLanguages%28%29", httpmock.NewStringResponder(200, `{"RetrieveProvisionedLanguages":[1033,1036]}`))
					return httpmock.NewStringResponse(200, `{"statecode":3,"statuscode":30}`), nil
				})
				if origin == "same" || origin == "unknown" {
					err := provision(t.Context(), env, 1031, true)
					if status == 31 {
						require.ErrorIs(t, err, errLanguageFailed)
					} else {
						require.ErrorIs(t, err, errLanguageCanceled)
					}
					if origin == "unknown" {
						require.ErrorContains(t, provision(t.Context(), env, 1031, true), "unknown")
					}
					require.Zero(t, writes)
				} else {
					require.NoError(t, provision(t.Context(), env, 1036, true))
					require.Equal(t, 1, writes)
				}
			})
		}
	}
}

func TestUnitEnvironmentLanguageResource_StaleBinding(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		missing    bool
	}{
		{"removed", httpmock.File("../environment/tests/resource/Validate_Create_Macro_Region/get_environment_no_dataverse.json").String(), 200, true},
		{"base", `{"properties":{"linkedEnvironmentMetadata":{"instanceUrl":"https://example.crm.dynamics.com","baseLanguage":1031}}}`, 200, true},
		{"incomplete", `{"properties":{"databaseType":"CommonDataService","provisioningState":"Succeeded"}}`, 200, false},
		{"partial", `{"properties":{"provisioningState":"Succeeded"}}`, 200, false},
		{"none", `{"properties":{"databaseType":"None","provisioningState":"Succeeded"}}`, 200, true},
		{"transition", `{"properties":{"provisioningState":"Updating"}}`, 200, false},
		{"denied", `{}`, 403, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			httpmock.Activate()
			defer httpmock.DeactivateAndReset()
			env, base := provisionFixture()
			httpmock.RegisterResponder("GET", adminAPI+"scopes/admin/environments/"+env, httpmock.NewStringResponder(tc.status, tc.body))
			cfg := &config.ProviderConfig{TestMode: true, Urls: config.ProviderConfigUrls{BapiUrl: "api.bap.microsoft.com"}}
			r, ok := NewEnvironmentLanguageResource().(*Resource)
			require.True(t, ok)
			r.client = newLanguagesClient(api.NewApiClientBase(cfg, api.NewAuthBase(cfg)))
			ctx := t.Context()
			var schema resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schema)
			state := tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(schema.Schema.Type().TerraformType(ctx), nil)}
			diags := state.SetAttribute(ctx, path.Root("id"), env+"/1031")
			diags.Append(state.SetAttribute(ctx, path.Root("environment_id"), env)...)
			diags.Append(state.SetAttribute(ctx, path.Root("language_code"), int64(1031))...)
			require.False(t, diags.HasError(), "%v", diags)
			read := resource.ReadResponse{State: state}
			r.Read(ctx, resource.ReadRequest{State: state}, &read)
			del := resource.DeleteResponse{State: state}
			r.Delete(ctx, resource.DeleteRequest{State: state}, &del)
			require.Equal(t, tc.missing, read.State.Raw.IsNull())
			require.Equal(t, !tc.missing, read.Diagnostics.HasError())
			require.Equal(t, !tc.missing, del.Diagnostics.HasError())
			if tc.missing {
				var imported resource.ImportStateResponse
				r.ImportState(ctx, resource.ImportStateRequest{ID: env + "/1031"}, &imported)
				require.True(t, imported.Diagnostics.HasError())
				require.Error(t, provision(ctx, env, 1031, true))
			}
			require.Zero(t, httpmock.GetCallCountInfo()["POST "+base+"DeprovisionLanguage"])
		})
	}
}
