// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package languages_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/mocks"
	"github.com/stretchr/testify/require"
)

const (
	languageAddress = "powerplatform_environment_language.extra"
	environmentID   = "00000000-0000-0000-0000-000000000001"
	environmentURL  = "https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments/" + environmentID
	operationID     = "11111111-1111-1111-1111-111111111111"
)

func languageConfig(options string) string {
	return `resource "powerplatform_environment_language" "extra" {
  environment_id = "` + environmentID + `"
  language_code  = 1031
  ` + options + `
}`
}

func TestAccEnvironmentLanguageResource_Validate_Create_HappyPath(t *testing.T) {
	config := `resource "powerplatform_environment" "test" {
  display_name     = "` + mocks.TestName() + `-tf1354-` + uuid.NewString()[:8] + `"
  location         = "unitedstates"
  environment_type = "Sandbox"
  dataverse = {
    language_code     = 1033
    currency_code     = "USD"
    security_group_id = "00000000-0000-0000-0000-000000000000"
  }
}

resource "powerplatform_environment_language" "extra" {
  environment_id = powerplatform_environment.test.id
  language_code  = 1031
}`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.TestCheckResourceAttr(languageAddress, "language_code", "1031")},
			{ResourceName: languageAddress, ImportState: true, ImportStateVerify: true},
		},
	})
}

type languageServer struct {
	dataverseURL, operationURL string
	installed                  bool
	code                       int
	creates, polls, deletes    int
	cleanup                    bool
}

func mockLanguageServer(t *testing.T) *languageServer {
	t.Helper()
	httpmock.Activate()
	t.Cleanup(httpmock.DeactivateAndReset)
	instance := "https://" + uuid.NewString() + ".crm4.dynamics.com/"
	s := &languageServer{code: 1031, dataverseURL: instance + "api/data/v9.2/"}
	s.operationURL = s.dataverseURL + "asyncoperations%28" + operationID + "%29?%24select=statecode%2Cstatuscode"
	metadata := httpmock.NewStringResponder(200, `{"location":"unitedstates","properties":{"linkedEnvironmentMetadata":{"instanceUrl":"`+instance+`","baseLanguage":1033}}}`)
	httpmock.RegisterResponder("GET", environmentURL, metadata)
	httpmock.RegisterResponder("GET", strings.Replace(environmentURL, environmentID, operationID, 1), metadata)
	httpmock.RegisterResponder("GET", "https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/locations", httpmock.NewStringResponder(200, `{"tenantProvisioningMode":"region"}`))
	httpmock.RegisterResponder("GET", "https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/locations/unitedstates/environmentLanguages?api-version=2023-06-01", httpmock.NewStringResponder(200, `{"value":[{"properties":{"localeId":1031}},{"properties":{"localeId":1036}}]}`))
	httpmock.RegisterResponder("GET", s.dataverseURL+"RetrieveProvisionedLanguages%28%29", func(*http.Request) (*http.Response, error) {
		codes := []int{1033}
		if s.installed {
			codes = append(codes, s.code)
		}
		return httpmock.NewJsonResponse(200, map[string][]int{"RetrieveProvisionedLanguages": codes})
	})
	httpmock.RegisterResponder("GET", s.dataverseURL+"asyncoperations", httpmock.NewStringResponder(200, `{"value":[]}`))
	httpmock.RegisterResponder("POST", s.dataverseURL+"ProvisionLanguageAsync", func(req *http.Request) (*http.Response, error) {
		s.creates++
		var body map[string]int
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || (body["Language"] != 1031 && body["Language"] != 1036) || s.installed {
			return nil, fmt.Errorf("unexpected provision request: %v", body)
		}
		s.code = body["Language"]
		return httpmock.NewJsonResponse(200, map[string]string{"AsyncOperationId": operationID})
	})
	httpmock.RegisterResponder("GET", s.operationURL, func(*http.Request) (*http.Response, error) {
		s.polls++
		s.installed = true
		return httpmock.NewStringResponse(200, `{"statecode":3,"statuscode":30}`), nil
	})
	httpmock.RegisterResponder("POST", s.dataverseURL+"DeprovisionLanguage", func(req *http.Request) (*http.Response, error) {
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body["Language"] != float64(s.code) || body["CleanupLanguageRows"] != s.cleanup {
			return nil, fmt.Errorf("unexpected deprovision request: %v", body)
		}
		s.deletes++
		s.installed = false
		return httpmock.NewStringResponse(204, ""), nil
	})
	return s
}

func TestUnitEnvironmentLanguageResource_Lifecycle(t *testing.T) {
	s := mockLanguageServer(t)
	s.cleanup = true
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories, Steps: []resource.TestStep{
		{Config: languageConfig(""), Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(languageAddress, "id", environmentID+"/1031"),
			resource.TestCheckResourceAttr(languageAddress, "wait_for_completion", "true"),
			resource.TestCheckResourceAttr(languageAddress, "cleanup_language_rows", "false"))},
		{ResourceName: languageAddress, ImportState: true, ImportStateVerify: true},
		{Config: languageConfig(`wait_for_completion = false
  cleanup_language_rows = true
  timeouts = { delete = "150m" }`), Check: resource.TestCheckResourceAttr(languageAddress, "wait_for_completion", "false")},
	}})
	require.Equal(t, 1, s.creates)
	require.Equal(t, 1, s.polls)
	require.Equal(t, 1, s.deletes)
}

func TestUnitEnvironmentLanguageResource_UncertainDelete(t *testing.T) {
	s := mockLanguageServer(t)
	httpmock.RegisterResponder("POST", s.dataverseURL+"DeprovisionLanguage", func(*http.Request) (*http.Response, error) {
		s.deletes++
		return httpmock.NewStringResponse(499, "{}"), nil
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: languageConfig("")},
			{Config: languageConfig(""), Destroy: true, ExpectError: regexp.MustCompile("Cannot deprovision")},
			{Config: languageConfig(""), Destroy: true, ExpectError: regexp.MustCompile("Unconfirmed Dataverse")},
			{PreConfig: func() { s.installed = false }, Config: languageConfig(""), Destroy: true},
		},
	})
	require.Equal(t, 1, s.deletes)
}

func TestUnitEnvironmentLanguageResource_DeleteRejected(t *testing.T) {
	s := mockLanguageServer(t)
	httpmock.RegisterResponder("POST", s.dataverseURL+"DeprovisionLanguage", func(*http.Request) (*http.Response, error) {
		s.deletes++
		if s.deletes == 1 {
			return httpmock.NewStringResponse(403, "{}"), nil
		}
		s.installed = false
		return httpmock.NewStringResponse(204, ""), nil
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: languageConfig("")},
			{Config: languageConfig(""), Destroy: true, ExpectError: regexp.MustCompile("403")},
			{Config: languageConfig(""), Destroy: true},
		},
	})
	require.Equal(t, 2, s.deletes)
}

func TestUnitEnvironmentLanguageResource_Adopt(t *testing.T) {
	s := mockLanguageServer(t)
	s.installed = true
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories, Steps: []resource.TestStep{{Config: languageConfig("")}}})
	require.Zero(t, s.creates)
	require.Zero(t, s.polls)
	require.Equal(t, 1, s.deletes)
}

func TestUnitEnvironmentLanguageResource_PendingInstallation(t *testing.T) {
	s := mockLanguageServer(t)
	httpmock.RegisterResponder("GET", s.dataverseURL+"asyncoperations?%24filter=name+eq+%27ProvisionLanguage%27+and+statecode+ne+3&%24select=asyncoperationid&%24top=1", httpmock.NewStringResponder(200, `{"value":[{"asyncoperationid":"`+operationID+`"}]}`))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: languageConfig("wait_for_completion = false"), ExpectError: regexp.MustCompile("already running")},
			{Config: languageConfig("")},
		},
	})
	require.Zero(t, s.creates)
	require.Equal(t, 1, s.polls)
}

func TestUnitEnvironmentLanguageResource_NoWait(t *testing.T) {
	s := mockLanguageServer(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: languageConfig("wait_for_completion = false"), ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(languageAddress, plancheck.ResourceActionCreate)}}},
		},
	})
	require.Equal(t, 1, s.creates)
	require.Zero(t, s.polls)
	require.Zero(t, s.deletes)
}

func TestUnitEnvironmentLanguageResource_DriftAndReplacement(t *testing.T) {
	s := mockLanguageServer(t)
	replacement := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(languageAddress, plancheck.ResourceActionReplace)}}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: languageConfig("")},
			{PreConfig: func() { s.installed = false }, Config: languageConfig("")},
			{Config: strings.Replace(languageConfig(""), "1031", "1036", 1), ConfigPlanChecks: replacement},
			{Config: strings.NewReplacer(environmentID, operationID, "1031", "1036").Replace(languageConfig("")), ConfigPlanChecks: replacement},
		},
	})
	require.Equal(t, 4, s.creates)
	require.Equal(t, 3, s.deletes)
}

func TestUnitEnvironmentLanguageResource_Validation(t *testing.T) {
	for _, tc := range []struct{ name, environment, message string }{
		{"Dataverse", `{"properties":{}}`, "requires Dataverse"},
		{"BaseLanguage", `{"properties":{"linkedEnvironmentMetadata":{"instanceUrl":"https://example.crm4.dynamics.com/","baseLanguage":1031}}}`, "cannot manage base language"},
		{"Unavailable", "", "is not available"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := mockLanguageServer(t)
			config := languageConfig("")
			if tc.environment != "" {
				httpmock.RegisterResponder("GET", environmentURL, httpmock.NewStringResponder(200, tc.environment))
			} else {
				config = strings.Replace(config, "1031", "9999", 1)
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(tc.message)}},
			})
			require.Zero(t, s.creates)
			require.Zero(t, s.deletes)
		})
	}
}

func TestUnitEnvironmentLanguageResource_MalformedResponse(t *testing.T) {
	s := mockLanguageServer(t)
	httpmock.RegisterResponder("GET", s.dataverseURL+"RetrieveProvisionedLanguages%28%29", httpmock.NewStringResponder(200, `{}`))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps:                    []resource.TestStep{{Config: languageConfig(""), ExpectError: regexp.MustCompile("no language codes")}},
	})
	require.Zero(t, s.creates)
}

func TestUnitEnvironmentLanguageResource_InvalidOperationID(t *testing.T) {
	s := mockLanguageServer(t)
	httpmock.RegisterResponder("POST", s.dataverseURL+"ProvisionLanguageAsync", httpmock.NewStringResponder(200, `{"AsyncOperationId":"not-a-guid"}`))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps:                    []resource.TestStep{{Config: languageConfig(""), ExpectError: regexp.MustCompile(`valid AsyncOperationId`)}},
	})
}

func TestUnitEnvironmentLanguageResource_ImportValidation(t *testing.T) {
	s := mockLanguageServer(t)
	s.installed = true
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: languageConfig("")},
			{ResourceName: languageAddress, ImportState: true, ImportStateId: environmentID + "/invalid", ExpectError: regexp.MustCompile("Invalid import ID")},
			{ResourceName: languageAddress, ImportState: true, ImportStateId: environmentID + "/1033", ExpectError: regexp.MustCompile("cannot manage base language")},
		},
	})
	require.Zero(t, s.creates)
}

func TestUnitEnvironmentLanguageResource_Timeout(t *testing.T) {
	s := mockLanguageServer(t)
	httpmock.RegisterResponder("GET", s.operationURL, httpmock.NewStringResponder(200, `{"statecode":2,"statuscode":20}`))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories,
		Steps:                    []resource.TestStep{{Config: languageConfig(`timeouts = {create = "1s"}`), ExpectError: regexp.MustCompile(`context deadline\s+exceeded`)}},
	})
	require.Equal(t, 1, s.creates)
}

func TestUnitEnvironmentLanguageResource_OperationFailure(t *testing.T) {
	for _, tc := range []struct {
		status  int
		message string
	}{{31, "failed"}, {32, "canceled"}} {
		t.Run(tc.message, func(t *testing.T) {
			s := mockLanguageServer(t)
			httpmock.RegisterResponder("GET", s.operationURL, httpmock.NewStringResponder(200, fmt.Sprintf(`{"statecode":3,"statuscode":%d}`, tc.status)))
			resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: mocks.TestUnitTestProtoV6ProviderFactories, Steps: []resource.TestStep{{Config: languageConfig(""), ExpectError: regexp.MustCompile(`operation .*` + tc.message)}}})
			require.Equal(t, 1, s.creates)
		})
	}
}
