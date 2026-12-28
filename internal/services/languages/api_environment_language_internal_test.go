// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package languages

import (
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/config"
	"github.com/stretchr/testify/require"
)

func TestUnitEnvironmentLanguageResource_VisibilityRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()
		const host = "example.crm.dynamics.com"
		const base = "https://" + host + "/api/data/v9.2/"
		const id = "00000000-0000-0000-0000-000000000001"
		cfg := &config.ProviderConfig{TestMode: true}
		client := newLanguagesClient(api.NewApiClientBase(cfg, api.NewAuthBase(cfg)))
		httpmock.RegisterResponder("GET", base+"asyncoperations%28"+id+"%29", httpmock.NewStringResponder(http.StatusNotFound, `{}`))
		httpmock.RegisterResponder("GET", base+"RetrieveProvisionedLanguages%28%29", httpmock.NewStringResponder(http.StatusOK, `{"RetrieveProvisionedLanguages":[1033]}`))

		// Each visibility window allows one initial GET and four 15-second retries.
		start := time.Now()
		require.ErrorContains(t, client.waitForLanguage(t.Context(), host, id, 1031), "reading operation")
		require.Equal(t, 5, httpmock.GetTotalCallCount())
		require.Equal(t, time.Minute, time.Since(start))

		httpmock.ZeroCallCounters()
		start = time.Now()
		require.ErrorContains(t, client.confirmLanguage(t.Context(), host, 1031), "not provisioned")
		require.Equal(t, 5, httpmock.GetTotalCallCount())
		require.Equal(t, time.Minute, time.Since(start))
	})
}

// A queued job may not be readable yet. Its completion and the updated list of
// languages may also become visible on different reads. Neither gap should cause
// a second installation or leave the next Terraform refresh reporting drift.
func TestUnitEnvironmentLanguageResource_EventualConsistency(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()
		const id = "00000000-0000-0000-0000-000000000001"
		const base = "https://example.crm.dynamics.com/api/data/v9.2/"
		cfg := &config.ProviderConfig{TestMode: true, Urls: config.ProviderConfigUrls{BapiUrl: "api.bap.microsoft.com"}}
		client := newLanguagesClient(api.NewApiClientBase(cfg, api.NewAuthBase(cfg)))
		httpmock.RegisterResponder("GET", "https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments/"+id, httpmock.NewStringResponder(200, `{"location":"unitedstates","properties":{"linkedEnvironmentMetadata":{"baseLanguage":1033,"instanceUrl":"https://example.crm.dynamics.com"}}}`))
		httpmock.RegisterResponder("GET", "https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/locations", httpmock.NewStringResponder(200, `{"tenantProvisioningMode":"region"}`))
		httpmock.RegisterResponder("GET", "https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/locations/unitedstates/environmentLanguages", httpmock.NewStringResponder(200, `{"value":[{"properties":{"localeId":1031}}]}`))
		reads := 0
		httpmock.RegisterResponder("GET", base+"RetrieveProvisionedLanguages%28%29", func(*http.Request) (*http.Response, error) {
			reads++
			if reads < 3 {
				return httpmock.NewStringResponse(200, `{"RetrieveProvisionedLanguages":[1033]}`), nil
			}
			return httpmock.NewStringResponse(200, `{"RetrieveProvisionedLanguages":[1033,1031]}`), nil
		})
		httpmock.RegisterResponder("GET", base+"asyncoperations", httpmock.NewStringResponder(200, `{"value":[]}`))
		httpmock.RegisterResponder("POST", base+"ProvisionLanguageAsync", httpmock.NewStringResponder(http.StatusAccepted, `{"AsyncOperationId":"`+id+`"}`).Once())
		httpmock.RegisterResponder("GET", base+"asyncoperations%28"+id+"%29", httpmock.NewStringResponder(404, `{}`).Then(httpmock.NewStringResponder(200, `{"statecode":2,"statuscode":20}`)).Then(httpmock.NewStringResponder(200, `{"statecode":3,"statuscode":30}`)))
		err := client.ensureLanguage(t.Context(), ResourceModel{EnvironmentID: types.StringValue(id), LanguageCode: types.Int64Value(1031), WaitForCompletion: types.BoolValue(true)})
		require.NoError(t, err)
		require.Equal(t, 3, reads)
	})
}
