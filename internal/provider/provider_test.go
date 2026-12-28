// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package provider_test

import (
	"context"
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	framework "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	test "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/mocks"
	"github.com/microsoft/terraform-provider-power-platform/internal/provider"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/admin_management_application"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/analytics_data_export"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/application"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/authorization"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/capacity"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/connection"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/connectors"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/copilot_studio_application_insights"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/currencies"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/data_record"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/disaster_recovery"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/dlp_policy"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/enterprise_policy"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/environment"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/environment_group_rule_set"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/environment_groups"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/environment_settings"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/environment_templates"
	environmentvariable "github.com/microsoft/terraform-provider-power-platform/internal/services/environment_variable"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/environment_wave"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/languages"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/licensing"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/locations"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/managed_environment"
	managedsolution "github.com/microsoft/terraform-provider-power-platform/internal/services/managed_solution"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/powerapps"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/publisher"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/rest"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/role_based_access"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/solution"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/solution_checker_rules"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/tenant"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/tenant_isolation_policy"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/tenant_settings"
	"github.com/stretchr/testify/require"
)

func TestUnitPowerPlatformProviderHasChildDataSources_Basic(t *testing.T) {
	expectedDataSources := []datasource.DataSource{
		analytics_data_export.NewAnalyticsExportDataSource(),
		powerapps.NewEnvironmentPowerAppsDataSource(),
		environment.NewEnvironmentsDataSource(),
		environment_templates.NewEnvironmentTemplatesDataSource(),
		application.NewEnvironmentApplicationPackagesDataSource(),
		connectors.NewConnectorsDataSource(),
		solution.NewSolutionsDataSource(),
		dlp_policy.NewDataLossPreventionPolicyDataSource(),
		tenant_settings.NewTenantSettingsDataSource(),
		licensing.NewBillingPoliciesDataSource(),
		licensing.NewBillingPoliciesEnvironmetsDataSource(),
		locations.NewLocationsDataSource(),
		locations.NewMacroRegionsDataSource(),
		languages.NewLanguagesDataSource(),
		currencies.NewCurrenciesDataSource(),
		authorization.NewSecurityRolesDataSource(),
		environment_settings.NewEnvironmentSettingsDataSource(),
		application.NewTenantApplicationPackagesDataSource(),
		connection.NewConnectionsDataSource(),
		connection.NewConnectionSharesDataSource(),
		data_record.NewDataRecordDataSource(),
		publisher.NewPublishersDataSource(),
		rest.NewDataverseWebApiDatasource(),
		capacity.NewTenantCapcityDataSource(),
		tenant.NewTenantDataSource(),
		solution_checker_rules.NewSolutionCheckerRulesDataSource(),
		role_based_access.NewRbacRoleAssignmentsDataSource(),
		role_based_access.NewRoleDefinitionsDataSource(),
	}
	datasources := provider.NewPowerPlatformProvider(context.Background())().(*provider.PowerPlatformProvider).DataSources(context.Background())

	require.Equalf(t, len(expectedDataSources), len(datasources), "Expected %d data sources, got %d", len(expectedDataSources), len(datasources))
	for _, d := range datasources {
		require.Containsf(t, expectedDataSources, d(), "Data source %+v was not expected", d())
	}
}

func TestUnitPowerPlatformProviderHasChildResources_Basic(t *testing.T) {
	expectedResources := []resource.Resource{
		environment.NewEnvironmentResource(),
		environment_groups.NewEnvironmentGroupResource(),
		application.NewEnvironmentApplicationPackageInstallResource(),
		dlp_policy.NewDataLossPreventionPolicyResource(),
		solution.NewSolutionResource(),
		tenant_settings.NewTenantSettingsResource(),
		managed_environment.NewManagedEnvironmentResource(),
		managedsolution.NewManagedSolutionResource(),
		environmentvariable.NewEnvironmentVariableResource(),
		licensing.NewBillingPolicyResource(),
		licensing.NewBillingPolicyEnvironmentResource(),
		authorization.NewUserResource(),
		environment_settings.NewEnvironmentSettingsResource(),
		data_record.NewDataRecordResource(),
		publisher.NewPublisherResource(),
		rest.NewDataverseWebApiResource(),
		connection.NewConnectionResource(),
		connection.NewConnectionShareResource(),
		admin_management_application.NewAdminManagementApplicationResource(),
		environment_group_rule_set.NewEnvironmentGroupRuleSetResource(),
		enterprise_policy.NewEnterpisePolicyResource(),
		copilot_studio_application_insights.NewCopilotStudioApplicationInsightsResource(),
		tenant_isolation_policy.NewTenantIsolationPolicyResource(),
		environment_wave.NewEnvironmentWaveResource(),
		application.NewEnvironmentApplicationAdminResource(),
		application.NewApplicationUserResource(),
		application.NewSecurityRoleAssignmentResource(),
		role_based_access.NewRbacRoleAssignmentResource(),
		disaster_recovery.NewDisasterRecoveryResource(),
	}
	resources := provider.NewPowerPlatformProvider(context.Background())().(*provider.PowerPlatformProvider).Resources(context.Background())

	require.Equalf(t, len(expectedResources), len(resources), "Expected %d resources, got %d", len(expectedResources), len(resources))
	for _, r := range resources {
		require.Containsf(t, expectedResources, r(), "Resource %+v was not expected", r())
	}
}

func TestUnitPowerPlatformProvider_Validate_Telementry_Optout_Is_False(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()

	mocks.ActivateEnvironmentHttpMocks()

	httpmock.RegisterRegexpResponder("GET", regexp.MustCompile(`^https://api\.bap\.microsoft\.com/providers/Microsoft\.BusinessAppPlatform/scopes/admin/environments/(00000000-0000-0000-0000-000000000001|00000000-0000-0000-0000-000000000002)\?%24expand=permissions%2Cproperties.capacity%2Cproperties%2FbillingPolicy&api-version=2023-06-01$`),
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("../services/environment/tests/datasource/Validate_Read/get_environments.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments?%24expand=properties%2FbillingPolicy%2Cproperties%2FcopilotPolicies&api-version=2023-06-01`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("../services/environment/tests/datasource/Validate_Read/get_environments.json").String()), nil
		})

	test.Test(t, test.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []test.TestStep{
			{
				Config: `provider "powerplatform" {
					use_cli = true
					telemetry_optout = false
				}	
				data "powerplatform_environments" "all" {}`,
			},
		},
	})
}

func TestUnitPowerPlatformProvider_Validate_Telementry_Optout_Is_True(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()

	mocks.ActivateEnvironmentHttpMocks()

	httpmock.RegisterRegexpResponder("GET", regexp.MustCompile(`^https://api\.bap\.microsoft\.com/providers/Microsoft\.BusinessAppPlatform/scopes/admin/environments/(00000000-0000-0000-0000-000000000001|00000000-0000-0000-0000-000000000002)\?%24expand=permissions%2Cproperties.capacity%2Cproperties%2FbillingPolicy&api-version=2023-06-01$`),
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("../services/environment/tests/datasource/Validate_Read/get_environments.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments?%24expand=properties%2FbillingPolicy%2Cproperties%2FcopilotPolicies&api-version=2023-06-01`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("../services/environment/tests/datasource/Validate_Read/get_environments.json").String()), nil
		})

	test.Test(t, test.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []test.TestStep{
			{
				Config: `provider "powerplatform" {
					use_cli = true
					telemetry_optout = true
				}	
				data "powerplatform_environments" "all" {}`,
			},
		},
	})
}

func TestUnitPowerPlatformProvider_OidcAssertionWarning(t *testing.T) {
	const (
		connectionID = "dummy-connection"
		token        = "dummy-assertion"
		file         = "/dummy/token-file"
	)
	for _, tc := range []struct {
		name          string
		hcl           map[string]string
		envConnection string
		envToken      string
		envFile       string
		useCLI        bool
		wantWarning   bool
	}{
		{name: "direct token", hcl: map[string]string{"azdo_service_connection_id": connectionID, "oidc_token": token}, wantWarning: true},
		{name: "file from environment", hcl: map[string]string{"azdo_service_connection_id": connectionID}, envFile: file, wantWarning: true},
		{name: "connection from environment", hcl: map[string]string{"oidc_token_file_path": file}, envConnection: connectionID, wantWarning: true},
		{name: "token from environment", envConnection: connectionID, envToken: token, wantWarning: true},
		{name: "both from environment", envConnection: connectionID, envToken: token, envFile: file, wantWarning: true},
		{name: "pipeline request token only", envConnection: connectionID},
		{name: "generic OIDC", envToken: token, envFile: file},
		{name: "empty HCL token overrides environment", hcl: map[string]string{"oidc_token": ""}, envConnection: connectionID, envToken: token},
		{name: "CLI takes precedence", useCLI: true, envConnection: connectionID, envToken: token},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("POWER_PLATFORM_AZDO_SERVICE_CONNECTION_ID", tc.envConnection)
			t.Setenv("ARM_OIDC_TOKEN", tc.envToken)
			t.Setenv("ARM_OIDC_TOKEN_FILE_PATH", tc.envFile)
			t.Setenv("ARM_OIDC_REQUEST_TOKEN", "dummy-request")
			t.Setenv("ARM_OIDC_REQUEST_URL", "https://dummy.invalid/request")

			ctx := t.Context()
			p, ok := provider.NewPowerPlatformProvider(ctx)().(*provider.PowerPlatformProvider)
			require.True(t, ok)
			var schema framework.SchemaResponse
			p.Schema(ctx, framework.SchemaRequest{}, &schema)
			object, ok := schema.Schema.Type().TerraformType(ctx).(tftypes.Object)
			require.True(t, ok)
			attrs := make(map[string]tftypes.Value)
			for name, typ := range object.AttributeTypes {
				attrs[name] = tftypes.NewValue(typ, nil)
			}
			attrs["use_oidc"] = tftypes.NewValue(tftypes.Bool, true)
			attrs["use_cli"] = tftypes.NewValue(tftypes.Bool, tc.useCLI)
			attrs["use_dev_cli"] = tftypes.NewValue(tftypes.Bool, false)
			attrs["client_id"] = tftypes.NewValue(tftypes.String, "dummy-client")
			attrs["tenant_id"] = tftypes.NewValue(tftypes.String, "dummy-tenant")
			for name, value := range tc.hcl {
				attrs[name] = tftypes.NewValue(tftypes.String, value)
			}
			req := framework.ConfigureRequest{Config: tfsdk.Config{Schema: schema.Schema, Raw: tftypes.NewValue(object, attrs)}}
			var resp framework.ConfigureResponse
			p.Configure(ctx, req, &resp)
			require.False(t, resp.Diagnostics.HasError())
			if !tc.wantWarning {
				require.Empty(t, resp.Diagnostics)
				return
			}

			require.True(t, p.Config.IsAzDOWorkloadIdentityFederationProvided())
			require.Equal(t, "dummy-request", p.Config.OidcRequestToken)
			require.Len(t, resp.Diagnostics.Warnings(), 1)
			warning := resp.Diagnostics[0]
			require.Equal(t, "OIDC token or token file ignored", warning.Summary())
			for _, value := range []string{connectionID, token, file, "dummy-client", "dummy-tenant", "dummy-request", "dummy.invalid"} {
				require.NotContains(t, warning.Detail(), value)
			}
		})
	}
}

func TestUnitPowerPlatformProvider_PartnerId_Valid(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()

	mocks.ActivateEnvironmentHttpMocks()

	httpmock.RegisterRegexpResponder("GET", regexp.MustCompile(`^https://api\.bap\.microsoft\.com/providers/Microsoft\.BusinessAppPlatform/scopes/admin/environments/(00000000-0000-0000-0000-000000000001|00000000-0000-0000-0000-000000000002)\?%24expand=permissions%2Cproperties.capacity%2Cproperties%2FbillingPolicy&api-version=2023-06-01$`),
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("../services/environment/tests/datasource/Validate_Read/get_environments.json").String()), nil
		})

	httpmock.RegisterResponder("GET", `https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments?%24expand=properties%2FbillingPolicy%2Cproperties%2FcopilotPolicies&api-version=2023-06-01`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("../services/environment/tests/datasource/Validate_Read/get_environments.json").String()), nil
		})

	test.Test(t, test.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []test.TestStep{
			{
				Config: `provider "powerplatform" {
                                       use_cli = true
                                       partner_id = "00000000-0000-0000-0000-000000000001"
                               }
                               data "powerplatform_environments" "all" {}`,
			},
		},
	})
}

func TestUnitPowerPlatformProvider_PartnerId_Invalid(t *testing.T) {
	test.Test(t, test.TestCase{
		IsUnitTest:               true,
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []test.TestStep{
			{
				Config: `provider "powerplatform" {
                                       partner_id = "invalid-guid"
                               }
                               data "powerplatform_environments" "all" {}`,
				ExpectError: regexp.MustCompile("Invalid UUID"),
			},
		},
	})
}
