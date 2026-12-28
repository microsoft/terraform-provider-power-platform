// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package languages

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/config"
	"github.com/stretchr/testify/require"
)

const (
	firstJob  = "11111111-1111-1111-1111-111111111111"
	secondJob = "22222222-2222-2222-2222-222222222222"
)

// Each call builds an independent client, as Terraform can do for two resources
// targeting the same Dataverse organization.
func provision(ctx context.Context, env string, code int64, wait bool) error {
	cfg := &config.ProviderConfig{TestMode: true, Urls: config.ProviderConfigUrls{BapiUrl: "api.bap.microsoft.com"}}
	client := newLanguagesClient(api.NewApiClientBase(cfg, api.NewAuthBase(cfg)))
	return client.ensureLanguage(ctx, ResourceModel{EnvironmentID: types.StringValue(env), LanguageCode: types.Int64Value(code), WaitForCompletion: types.BoolValue(wait)})
}

func provisionFixture() (env, base string) {
	env = uuid.NewString()
	instance := "https://" + env + ".crm.dynamics.com"
	base = instance + "/api/data/v9.2/"
	const bap = "https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/"
	httpmock.RegisterResponder("GET", bap+"scopes/admin/environments/"+env, httpmock.NewStringResponder(200, `{"location":"unitedstates","properties":{"linkedEnvironmentMetadata":{"baseLanguage":1033,"instanceUrl":"`+instance+`"}}}`))
	httpmock.RegisterResponder("GET", bap+"locations", httpmock.NewStringResponder(200, `{"tenantProvisioningMode":"region"}`))
	httpmock.RegisterResponder("GET", bap+"locations/unitedstates/environmentLanguages", httpmock.NewStringResponder(200, `{"value":[{"properties":{"localeId":1031}},{"properties":{"localeId":1036}}]}`))
	httpmock.RegisterResponder("GET", base+"RetrieveProvisionedLanguages%28%29", httpmock.NewStringResponder(200, `{"RetrieveProvisionedLanguages":[1033]}`))
	httpmock.RegisterResponder("GET", base+"asyncoperations", httpmock.NewStringResponder(200, `{"value":[]}`))
	return env, base
}

func TestUnitEnvironmentLanguageResource_ParallelCreates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()
		env, base := provisionFixture()
		other, otherBase := provisionFixture()
		var writes atomic.Int32
		release := make(chan struct{})
		httpmock.RegisterResponder("POST", base+"ProvisionLanguageAsync", func(*http.Request) (*http.Response, error) {
			writes.Add(1)
			<-release
			return httpmock.NewStringResponse(202, `{"AsyncOperationId":"`+firstJob+`"}`), nil
		})
		httpmock.RegisterResponder("POST", otherBase+"ProvisionLanguageAsync", httpmock.NewStringResponder(202, `{"AsyncOperationId":"`+secondJob+`"}`))
		first := make(chan error, 1)
		go func() { first <- provision(t.Context(), env, 1031, false) }()
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		blocked := make(chan error, 1)
		go func() { blocked <- provision(ctx, env, 1036, true) }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		beforeRelease := writes.Load()
		// This must not contend with the first environment's blocked POST.
		require.NoError(t, provision(t.Context(), other, 1031, false))
		close(release)
		require.NoError(t, <-first)
		require.EqualValues(t, 1, beforeRelease)
		require.ErrorIs(t, <-blocked, context.Canceled)
		// The 202 is known locally but the server still lists no job and no language.
		httpmock.RegisterResponder("GET", base+"asyncoperations%28"+firstJob+"%29", httpmock.NewStringResponder(404, "{}"))
		require.ErrorIs(t, provision(t.Context(), env, 1031, false), errLanguageBusy)
		require.ErrorIs(t, provision(t.Context(), env, 1036, false), errLanguageBusy)
		require.EqualValues(t, 1, writes.Load())
	})
}

func TestUnitEnvironmentLanguageResource_QueuedCreateResumesNoWaitJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()
		env, base := provisionFixture()
		release := make(chan struct{})
		httpmock.RegisterResponder("POST", base+"ProvisionLanguageAsync", func(*http.Request) (*http.Response, error) {
			<-release
			return httpmock.NewStringResponse(202, `{"AsyncOperationId":"`+firstJob+`"}`), nil
		})
		// The collection never shows the job. Its ID becomes readable one
		// interval before the installed list catches up.
		httpmock.RegisterResponder("GET", base+"asyncoperations%28"+firstJob+"%29", httpmock.NewStringResponder(404, `{}`).Then(httpmock.NewStringResponder(200, `{"statecode":3,"statuscode":30}`)))
		start := time.Now()
		httpmock.RegisterResponder("GET", base+"RetrieveProvisionedLanguages%28%29", func(*http.Request) (*http.Response, error) {
			if time.Since(start) < 30*time.Second {
				return httpmock.NewStringResponse(200, `{"RetrieveProvisionedLanguages":[1033]}`), nil
			}
			return httpmock.NewStringResponse(200, `{"RetrieveProvisionedLanguages":[1033,1031]}`), nil
		})
		results := make(chan error, 2)
		go func() { results <- provision(t.Context(), env, 1031, false) }()
		synctest.Wait()
		go func() { results <- provision(t.Context(), env, 1031, true) }()
		synctest.Wait()
		close(release)
		require.NoError(t, <-results)
		require.NoError(t, <-results)
		require.Equal(t, 1, httpmock.GetCallCountInfo()["POST "+base+"ProvisionLanguageAsync"])
		require.Equal(t, 30*time.Second, time.Since(start))
	})
}

func TestUnitEnvironmentLanguageResource_ClientClosedRequest(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	env, base := provisionFixture()
	httpmock.RegisterResponder("POST", base+"ProvisionLanguageAsync", httpmock.NewStringResponder(499, "{}"))
	require.Error(t, provision(t.Context(), env, 1031, false))
	require.ErrorContains(t, provision(t.Context(), env, 1031, true), "unknown")
	require.Equal(t, 1, httpmock.GetCallCountInfo()["POST "+base+"ProvisionLanguageAsync"])
}

func TestUnitEnvironmentLanguageResource_ConcurrentAdoption(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()
		env, base := provisionFixture()
		httpmock.RegisterResponder("GET", base+"RetrieveProvisionedLanguages%28%29", httpmock.NewStringResponder(200, `{"RetrieveProvisionedLanguages":[1033,1036]}`))
		release := make(chan struct{})
		httpmock.RegisterResponder("POST", base+"ProvisionLanguageAsync", func(*http.Request) (*http.Response, error) {
			<-release
			return httpmock.NewStringResponse(202, `{"AsyncOperationId":"`+firstJob+`"}`), nil
		})
		first := make(chan error, 1)
		go func() { first <- provision(t.Context(), env, 1031, false) }()
		synctest.Wait()
		nowait := provision(t.Context(), env, 1036, false)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		wait := provision(ctx, env, 1036, true)
		close(release)
		require.NoError(t, <-first)
		require.NoError(t, nowait)
		require.NoError(t, wait)
		require.Equal(t, 1, httpmock.GetCallCountInfo()["POST "+base+"ProvisionLanguageAsync"])
	})
}

func TestUnitEnvironmentLanguageResource_NoWaitStatus(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		retry        bool
	}{
		{"failed", `{"statecode":3,"statuscode":31}`, true},
		{"canceled", `{"statecode":3,"statuscode":32}`, true},
		{"pending", `{"statecode":2,"statuscode":20}`, false},
		{"settling", `{"statecode":3,"statuscode":30}`, false},
		{"incomplete", `{"statuscode":31}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			httpmock.Activate()
			defer httpmock.DeactivateAndReset()
			env, base := provisionFixture()
			httpmock.RegisterResponder("POST", base+"ProvisionLanguageAsync", httpmock.NewStringResponder(202, `{"AsyncOperationId":"`+firstJob+`"}`).Then(httpmock.NewStringResponder(202, `{"AsyncOperationId":"`+secondJob+`"}`)))
			read := base + "asyncoperations%28" + firstJob + "%29"
			httpmock.RegisterResponder("GET", read, httpmock.NewStringResponder(200, tc.status))
			require.NoError(t, provision(t.Context(), env, 1031, false))
			err := provision(t.Context(), env, 1036, false)
			if tc.retry {
				require.NoError(t, err)
				require.Equal(t, 2, httpmock.GetCallCountInfo()["POST "+base+"ProvisionLanguageAsync"])
			} else {
				require.Error(t, err)
				require.Equal(t, 1, httpmock.GetCallCountInfo()["POST "+base+"ProvisionLanguageAsync"])
			}
			require.Equal(t, 1, httpmock.GetCallCountInfo()["GET "+read])
		})
	}
}

func TestUnitEnvironmentLanguageResource_StalePendingCollection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()
		env, base := provisionFixture()
		httpmock.RegisterResponder("POST", base+"ProvisionLanguageAsync", httpmock.NewStringResponder(202, `{"AsyncOperationId":"`+firstJob+`"}`).Then(httpmock.NewStringResponder(202, `{"AsyncOperationId":"`+secondJob+`"}`)))
		require.NoError(t, provision(t.Context(), env, 1031, false))
		for _, id := range []string{firstJob, secondJob} {
			httpmock.RegisterResponder("GET", base+"asyncoperations%28"+id+"%29", httpmock.NewStringResponder(200, `{"statecode":3,"statuscode":30}`))
		}
		start := time.Now()
		httpmock.RegisterResponder("GET", base+"asyncoperations", func(*http.Request) (*http.Response, error) {
			if time.Since(start) < 30*time.Second {
				return httpmock.NewStringResponse(200, `{"value":[{"asyncoperationid":"`+firstJob+`"}]}`), nil
			}
			return httpmock.NewStringResponse(200, `{"value":[]}`), nil
		})
		httpmock.RegisterResponder("GET", base+"RetrieveProvisionedLanguages%28%29", func(*http.Request) (*http.Response, error) {
			if httpmock.GetCallCountInfo()["POST "+base+"ProvisionLanguageAsync"] == 2 {
				return httpmock.NewStringResponse(200, `{"RetrieveProvisionedLanguages":[1033,1031,1036]}`), nil
			}
			if httpmock.GetCallCountInfo()["GET "+base+"asyncoperations%28"+firstJob+"%29"] > 0 {
				return httpmock.NewStringResponse(200, `{"RetrieveProvisionedLanguages":[1033,1031]}`), nil
			}
			return httpmock.NewStringResponse(200, `{"RetrieveProvisionedLanguages":[1033]}`), nil
		})
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		require.NoError(t, provision(ctx, env, 1036, true))
		require.Equal(t, 30*time.Second, time.Since(start))
		require.Equal(t, 2, httpmock.GetCallCountInfo()["POST "+base+"ProvisionLanguageAsync"])
	})
}

func TestUnitEnvironmentLanguageResource_LostResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()
		env, base := provisionFixture()
		writes := 0
		httpmock.RegisterResponder("POST", base+"ProvisionLanguageAsync", func(*http.Request) (*http.Response, error) { writes++; return nil, errors.New("response lost") })
		require.Error(t, provision(t.Context(), env, 1031, true))
		require.Error(t, provision(t.Context(), env, 1031, true))
		require.Equal(t, 1, writes)
		httpmock.RegisterResponder("GET", base+"RetrieveProvisionedLanguages%28%29", httpmock.NewStringResponder(200, `{"RetrieveProvisionedLanguages":[1033,1031]}`))
		require.NoError(t, provision(t.Context(), env, 1031, true))
		require.Equal(t, 1, writes)
	})
}

func TestUnitEnvironmentLanguageResource_RecentCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()
		env, base := provisionFixture()
		start := time.Now()
		httpmock.RegisterResponder("GET", base+"asyncoperations", func(req *http.Request) (*http.Response, error) {
			filter := req.URL.Query().Get("$filter")
			if strings.Contains(filter, "statuscode eq 30") && strings.Contains(filter, "completedon ge ") {
				return httpmock.NewStringResponse(200, `{"value":[{"asyncoperationid":"`+firstJob+`"}]}`), nil
			}
			return httpmock.NewStringResponse(200, `{"value":[]}`), nil
		})
		httpmock.RegisterResponder("GET", base+"RetrieveProvisionedLanguages%28%29", func(*http.Request) (*http.Response, error) {
			if time.Since(start) < 30*time.Second {
				return httpmock.NewStringResponse(200, `{"RetrieveProvisionedLanguages":[1033]}`), nil
			}
			return httpmock.NewStringResponse(200, `{"RetrieveProvisionedLanguages":[1033,1031]}`), nil
		})
		httpmock.RegisterResponder("POST", base+"ProvisionLanguageAsync", httpmock.NewStringResponder(500, `{}`))
		// No local record, as on a fresh provider process. Neither retry may POST.
		require.Error(t, provision(t.Context(), env, 1031, false))
		require.Zero(t, time.Since(start))
		require.NoError(t, provision(t.Context(), env, 1031, true))
		require.Equal(t, 30*time.Second, time.Since(start))
		require.Zero(t, httpmock.GetCallCountInfo()["POST "+base+"ProvisionLanguageAsync"])
	})
}

func TestUnitEnvironmentLanguageResource_DifferentPendingLanguage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()
		env, base := provisionFixture()
		start := time.Now()
		checks, writes := 0, 0
		httpmock.RegisterResponder("GET", base+"asyncoperations", func(req *http.Request) (*http.Response, error) {
			if strings.Contains(req.URL.Query().Get("$filter"), "statecode ne 3") {
				checks++
				if checks == 1 {
					return httpmock.NewStringResponse(200, `{"value":[{"asyncoperationid":"`+firstJob+`"}]}`), nil
				}
			}
			return httpmock.NewStringResponse(200, `{"value":[]}`), nil
		})
		for _, id := range []string{firstJob, secondJob} {
			httpmock.RegisterResponder("GET", base+"asyncoperations%28"+id+"%29", httpmock.NewStringResponder(200, `{"statecode":3,"statuscode":30}`))
		}
		httpmock.RegisterResponder("GET", base+"RetrieveProvisionedLanguages%28%29", func(*http.Request) (*http.Response, error) {
			codes := []int{1033}
			if checks > 0 {
				codes = append(codes, 1036)
			}
			if writes > 0 {
				codes = append(codes, 1031)
			}
			return httpmock.NewJsonResponse(200, map[string][]int{"RetrieveProvisionedLanguages": codes})
		})
		httpmock.RegisterResponder("POST", base+"ProvisionLanguageAsync", func(req *http.Request) (*http.Response, error) {
			var body provisionLanguageDto
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Language != 1031 || checks < 2 || time.Since(start) < time.Minute {
				return nil, errors.New("wrong language or premature submission")
			}
			writes++
			return httpmock.NewStringResponse(202, `{"AsyncOperationId":"`+secondJob+`"}`), nil
		})
		require.NoError(t, provision(t.Context(), env, 1031, true))
		require.Equal(t, 1, writes)
	})
}
