// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package licensing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/config"
	"github.com/stretchr/testify/require"
)

const allocationLockEnvironmentID = "00000000-0000-0000-0000-000000000001"

func TestUnitCopilotCreditsAllocationLockSerializesReadModifyWrite(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()

	cfg := &config.ProviderConfig{
		TestMode: true,
		Urls: config.ProviderConfigUrls{
			PowerPlatformUrl:   "api.powerplatform.com",
			PowerPlatformScope: "scope",
		},
	}
	firstClient := NewLicensingClient(api.NewApiClientBase(cfg, api.NewAuthBase(cfg)))
	secondClient := NewLicensingClient(api.NewApiClientBase(cfg, api.NewAuthBase(cfg)))

	firstReadStarted := make(chan struct{})
	secondReadStarted := make(chan struct{})
	releaseFirstRead := make(chan struct{})
	var getCount atomic.Int32

	httpmock.RegisterNoResponder(func(req *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("no responder found for %s %s", req.Method, req.URL)
	})
	httpmock.RegisterResponder(http.MethodGet,
		"https://api.powerplatform.com/licensing/allocationsByEnvironment/"+allocationLockEnvironmentID+"?api-version=2024-10-01",
		func(*http.Request) (*http.Response, error) {
			readNumber := getCount.Add(1)
			switch readNumber {
			case 1:
				close(firstReadStarted)
				<-releaseFirstRead
			case 2:
				close(secondReadStarted)
			default:
			}
			return httpmock.NewStringResponse(http.StatusOK,
				httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/get_allocations_100.json").String()), nil
		})
	httpmock.RegisterResponder(http.MethodGet,
		"https://api.powerplatform.com/licensing/allocationsV2/availability?%24filter=environmentId+eq+%2700000000-0000-0000-0000-000000000001%27+and+EntitlementId+in+%28%27MCSMessages%27%29&api-version=2024-10-01",
		func(*http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK,
				httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/get_availability.json").String()), nil
		})

	var putBodies []CopilotCreditsAllocationPutDto
	var putBodiesMutex sync.Mutex
	httpmock.RegisterResponder(http.MethodPut,
		"https://api.powerplatform.com/licensing/allocationsV2?api-version=2024-10-01",
		func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			var body CopilotCreditsAllocationPutDto
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				return nil, err
			}
			putBodiesMutex.Lock()
			putBodies = append(putBodies, body)
			putBodiesMutex.Unlock()
			return httpmock.NewStringResponse(http.StatusOK,
				httpmock.File("test/resource/copilot_credits_allocation/Validate_CRUD/put_allocation.json").String()), nil
		})

	setResult := make(chan error, 1)
	go func() {
		setResult <- firstClient.SetCopilotCreditsAllocation(context.Background(), allocationLockEnvironmentID,
			CopilotCreditsCurrencyAllocationDto{
				CurrencyType: "MCSMessages",
				Allocated:    100,
				EnforcementRules: []CopilotCreditsEnforcementRuleDto{
					{RuleType: "TenantPool", Enabled: true},
				},
			})
	}()
	<-firstReadStarted

	resetStarted := make(chan struct{})
	resetResult := make(chan error, 1)
	go func() {
		close(resetStarted)
		resetResult <- secondClient.ResetCopilotCreditsAllocation(context.Background(), allocationLockEnvironmentID, "MCSSessions")
	}()
	<-resetStarted

	select {
	case <-secondReadStarted:
		t.Fatal("second allocation operation read the environment while the first read-modify-write transaction was in progress")
	case <-time.After(200 * time.Millisecond):
	}

	close(releaseFirstRead)
	require.NoError(t, <-setResult)
	require.NoError(t, <-resetResult)
	require.EqualValues(t, 2, getCount.Load())

	putBodiesMutex.Lock()
	defer putBodiesMutex.Unlock()
	require.Len(t, putBodies, 2)
	require.Equal(t, int64(25), entitlementQuantity(t, putBodies[0], "MCSSessions"))
	require.Equal(t, int64(0), entitlementQuantity(t, putBodies[1], "MCSSessions"))
	require.Equal(t, int64(100), entitlementQuantity(t, putBodies[1], "MCSMessages"))
}

func entitlementQuantity(t *testing.T, request CopilotCreditsAllocationPutDto, entitlementId string) int64 {
	t.Helper()
	for _, allocation := range request.AllocatedEntitlements {
		if allocation.EntitlementId == entitlementId {
			return allocation.Allocation.Quantity
		}
	}
	t.Fatalf("entitlement %q was not present in the allocation PUT", entitlementId)
	return -1
}
