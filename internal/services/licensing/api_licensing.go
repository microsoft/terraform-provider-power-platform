// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package licensing

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/constants"
	"github.com/microsoft/terraform-provider-power-platform/internal/customerrors"
)

func NewLicensingClient(apiClient *api.Client) Client {
	return Client{
		Api: apiClient,
	}
}

type Client struct {
	Api *api.Client
}

// Locks are process-wide because Terraform creates a separate client for each configured resource.
// The allocationsV2 endpoint replaces the complete environment record, so every read-modify-write
// transaction for one environment must share the same lock even when it uses a different client.
var copilotCreditsAllocationLocks = struct {
	sync.Mutex
	byEnvironment map[string]*sync.Mutex
}{byEnvironment: map[string]*sync.Mutex{}}

func lockCopilotCreditsAllocation(environmentId string) func() {
	key := strings.ToLower(environmentId)

	copilotCreditsAllocationLocks.Lock()
	environmentLock := copilotCreditsAllocationLocks.byEnvironment[key]
	if environmentLock == nil {
		environmentLock = &sync.Mutex{}
		copilotCreditsAllocationLocks.byEnvironment[key] = environmentLock
	}
	copilotCreditsAllocationLocks.Unlock()

	environmentLock.Lock()
	return environmentLock.Unlock
}

func (client *Client) GetBillingPolicies(ctx context.Context) ([]BillingPolicyDto, error) {
	apiUrl := &url.URL{
		Scheme: constants.HTTPS,
		Host:   client.Api.GetConfig().Urls.PowerPlatformUrl,
		Path:   "licensing/billingPolicies",
	}

	values := url.Values{}
	values.Add(constants.API_VERSION_PARAM, "2022-03-01-preview")
	apiUrl.RawQuery = values.Encode()

	policies := BillingPolicyArrayDto{}
	_, err := client.Api.Execute(ctx, nil, "GET", apiUrl.String(), nil, nil, []int{http.StatusOK}, &policies)

	return policies.Value, err
}

func (client *Client) GetBillingPolicy(ctx context.Context, billingId string) (*BillingPolicyDto, error) {
	apiUrl := &url.URL{
		Scheme: constants.HTTPS,
		Host:   client.Api.GetConfig().Urls.PowerPlatformUrl,
		Path:   fmt.Sprintf("/licensing/billingPolicies/%s", billingId),
	}

	values := url.Values{}
	values.Add(constants.API_VERSION_PARAM, "2022-03-01-preview")
	apiUrl.RawQuery = values.Encode()

	policy := BillingPolicyDto{}
	resp, err := client.Api.Execute(ctx, nil, "GET", apiUrl.String(), nil, nil, []int{http.StatusOK}, &policy)

	if err != nil {
		if resp != nil && resp.HttpResponse.StatusCode == http.StatusNotFound {
			return nil, customerrors.WrapIntoProviderError(err, customerrors.ErrorCode(constants.ERROR_OBJECT_NOT_FOUND), fmt.Sprintf("Billing Policy with ID '%s' not found", billingId))
		}
		return nil, err
	}
	return &policy, nil
}

func (client *Client) CreateBillingPolicy(ctx context.Context, policyToCreate billingPolicyCreateDto) (*BillingPolicyDto, error) {
	apiUrl := &url.URL{
		Scheme: constants.HTTPS,
		Host:   client.Api.GetConfig().Urls.PowerPlatformUrl,
		Path:   "/licensing/billingPolicies",
	}

	values := url.Values{}
	values.Add(constants.API_VERSION_PARAM, "2022-03-01-preview")
	apiUrl.RawQuery = values.Encode()

	policy := &BillingPolicyDto{}
	_, err := client.Api.Execute(ctx, nil, "POST", apiUrl.String(), nil, policyToCreate, []int{http.StatusCreated}, policy)
	if err != nil {
		return nil, err
	}

	// If billing policy status is not Enabled or Disabled, wait for it to reach a terminal state
	if policy.Status != "Enabled" && policy.Status != "Disabled" {
		policy, err = client.DoWaitForFinalStatus(ctx, policy)

		if err != nil {
			return nil, err
		}
	}

	return policy, err
}

func (client *Client) UpdateBillingPolicy(ctx context.Context, billingId string, policyToUpdate BillingPolicyUpdateDto) (*BillingPolicyDto, error) {
	apiUrl := &url.URL{
		Scheme: constants.HTTPS,
		Host:   client.Api.GetConfig().Urls.PowerPlatformUrl,
		Path:   fmt.Sprintf("/licensing/billingPolicies/%s", billingId),
	}

	values := url.Values{}
	values.Add(constants.API_VERSION_PARAM, "2022-03-01-preview")
	apiUrl.RawQuery = values.Encode()

	policy := &BillingPolicyDto{}
	_, err := client.Api.Execute(ctx, nil, "PUT", apiUrl.String(), nil, policyToUpdate, []int{http.StatusOK}, policy)

	// If billing policy status is not Enabled or Disabled, wait for it to reach a terminal state
	if policy.Status != "Enabled" && policy.Status != "Disabled" {
		policy, err = client.DoWaitForFinalStatus(ctx, policy)

		if err != nil {
			return nil, err
		}
	}

	return policy, err
}

func (client *Client) DeleteBillingPolicy(ctx context.Context, billingId string) error {
	apiUrl := &url.URL{
		Scheme: constants.HTTPS,
		Host:   client.Api.GetConfig().Urls.PowerPlatformUrl,
		Path:   fmt.Sprintf("/licensing/billingPolicies/%s", billingId),
	}

	values := url.Values{}
	values.Add(constants.API_VERSION_PARAM, "2022-03-01-preview")
	apiUrl.RawQuery = values.Encode()

	_, err := client.Api.Execute(ctx, nil, "DELETE", apiUrl.String(), nil, nil, []int{http.StatusNoContent}, nil)

	return err
}

func (client *Client) GetEnvironmentsForBillingPolicy(ctx context.Context, billingId string) ([]string, error) {
	apiUrl := &url.URL{
		Scheme: constants.HTTPS,
		Host:   client.Api.GetConfig().Urls.PowerPlatformUrl,
		Path:   fmt.Sprintf("licensing/billingPolicies/%s/environments", billingId),
	}

	values := url.Values{}
	values.Add(constants.API_VERSION_PARAM, "2022-03-01-preview")
	apiUrl.RawQuery = values.Encode()

	billingPolicyEnvironments := BillingPolicyEnvironmentsArrayResponseDto{}
	resp, err := client.Api.Execute(ctx, nil, "GET", apiUrl.String(), nil, nil, []int{http.StatusOK}, &billingPolicyEnvironments)
	if err != nil {
		if resp != nil && resp.HttpResponse.StatusCode == http.StatusNotFound {
			return nil, customerrors.WrapIntoProviderError(err, customerrors.ErrorCode(constants.ERROR_OBJECT_NOT_FOUND), fmt.Sprintf("Billing Policy with ID '%s' not found", billingId))
		}
		return nil, err
	}

	environments := []string{}
	for _, billingPolicyEnvironment := range billingPolicyEnvironments.Value {
		environments = append(environments, strings.ToLower(billingPolicyEnvironment.EnvironmentId))
	}
	return environments, err
}

func (client *Client) AddEnvironmentsToBillingPolicy(ctx context.Context, billingId string, environmentIds []string) error {
	if len(environmentIds) == 0 {
		return nil
	}
	apiUrl := &url.URL{
		Scheme: constants.HTTPS,
		Host:   client.Api.GetConfig().Urls.PowerPlatformUrl,
		Path:   fmt.Sprintf("licensing/billingPolicies/%s/environments/add", billingId),
	}

	values := url.Values{}
	values.Add(constants.API_VERSION_PARAM, "2022-03-01-preview")
	apiUrl.RawQuery = values.Encode()

	normalizedIds := make([]string, len(environmentIds))
	for i, id := range environmentIds {
		normalizedIds[i] = strings.ToLower(id)
	}

	environments := BillingPolicyEnvironmentsArrayDto{
		EnvironmentIds: normalizedIds,
	}
	_, err := client.Api.Execute(ctx, nil, "POST", apiUrl.String(), nil, environments, []int{http.StatusOK}, nil)

	return err
}

func (client *Client) RemoveEnvironmentsToBillingPolicy(ctx context.Context, billingId string, environmentIds []string) error {
	if len(environmentIds) == 0 {
		return nil
	}
	apiUrl := &url.URL{
		Scheme: constants.HTTPS,
		Host:   client.Api.GetConfig().Urls.PowerPlatformUrl,
		Path:   fmt.Sprintf("licensing/billingPolicies/%s/environments/remove", billingId),
	}

	values := url.Values{}
	values.Add(constants.API_VERSION_PARAM, "2022-03-01-preview")

	normalizedIds := make([]string, len(environmentIds))
	for i, id := range environmentIds {
		normalizedIds[i] = strings.ToLower(id)
	}
	apiUrl.RawQuery = values.Encode()

	environments := BillingPolicyEnvironmentsArrayDto{
		EnvironmentIds: normalizedIds,
	}
	_, err := client.Api.Execute(ctx, nil, "POST", apiUrl.String(), nil, environments, []int{http.StatusOK}, nil)

	return err
}

func (client *Client) DoWaitForFinalStatus(ctx context.Context, billingPolicyDto *BillingPolicyDto) (*BillingPolicyDto, error) {
	billingId := billingPolicyDto.Id

	for {
		billingPolicy, err := client.GetBillingPolicy(ctx, billingId)

		if err != nil {
			return nil, err
		}

		if billingPolicy.Status == "Enabled" || billingPolicy.Status == "Disabled" {
			return billingPolicy, nil
		}

		if err := client.Api.SleepWithContext(ctx, api.DefaultRetryAfter()); err != nil {
			return nil, err
		}

		tflog.Debug(ctx, fmt.Sprintf("Billing Policy Operation State: '%s'", billingPolicy.Status))
	}
}

func (client *Client) GetCopilotCreditsAllocationByEnvironment(ctx context.Context, environmentId string) (*CopilotCreditsAllocationByEnvironmentDto, error) {
	apiUrl := &url.URL{
		Scheme: constants.HTTPS,
		Host:   client.Api.GetConfig().Urls.PowerPlatformUrl,
		Path:   fmt.Sprintf("/licensing/allocationsByEnvironment/%s", environmentId),
	}
	values := url.Values{}
	values.Add(constants.API_VERSION_PARAM, "2024-10-01")
	apiUrl.RawQuery = values.Encode()

	allocation := &CopilotCreditsAllocationByEnvironmentDto{EnvironmentId: environmentId}
	resp, err := client.Api.Execute(ctx, nil, http.MethodGet, apiUrl.String(), nil, nil, []int{http.StatusOK}, allocation)
	if err != nil && resp != nil && resp.HttpResponse.StatusCode == http.StatusNotFound {
		return allocation, nil
	}
	return allocation, err
}

func (client *Client) GetCopilotCreditsAllocation(ctx context.Context, environmentId, entitlementId string) (CopilotCreditsCurrencyAllocationDto, error) {
	allocations, err := client.GetCopilotCreditsAllocationByEnvironment(ctx, environmentId)
	if err != nil {
		return CopilotCreditsCurrencyAllocationDto{}, err
	}

	for _, allocation := range allocations.CurrencyAllocations {
		if strings.EqualFold(allocation.CurrencyType, entitlementId) {
			return allocation, nil
		}
	}

	return defaultCopilotCreditsAllocation(entitlementId), nil
}

func (client *Client) GetCopilotCreditsAvailability(ctx context.Context, environmentId, entitlementId string) (CopilotCreditsEntitlementAvailabilityDto, error) {
	apiUrl := &url.URL{
		Scheme: constants.HTTPS,
		Host:   client.Api.GetConfig().Urls.PowerPlatformUrl,
		Path:   "/licensing/allocationsV2/availability",
	}
	values := url.Values{}
	values.Add(constants.API_VERSION_PARAM, "2024-10-01")
	values.Add("$filter", fmt.Sprintf("environmentId eq '%s' and EntitlementId in ('%s')", environmentId, entitlementId))
	apiUrl.RawQuery = values.Encode()

	availability := CopilotCreditsAvailabilityDto{}
	_, err := client.Api.Execute(ctx, nil, http.MethodGet, apiUrl.String(), nil, nil, []int{http.StatusOK}, &availability)
	if err != nil {
		return CopilotCreditsEntitlementAvailabilityDto{}, err
	}
	for _, entitlement := range availability.EntitlementAllocationsAvailable {
		if strings.EqualFold(entitlement.EntitlementId, entitlementId) {
			return entitlement, nil
		}
	}

	return CopilotCreditsEntitlementAvailabilityDto{}, fmt.Errorf("availability for entitlement %q was not returned for environment %q", entitlementId, environmentId)
}

func (client *Client) SetCopilotCreditsAllocation(ctx context.Context, environmentId string, allocation CopilotCreditsCurrencyAllocationDto) error {
	unlock := lockCopilotCreditsAllocation(environmentId)
	defer unlock()

	allocations, err := client.GetCopilotCreditsAllocationByEnvironment(ctx, environmentId)
	if err != nil {
		return err
	}

	var currentlyAllocated int64
	found := false
	for index, existing := range allocations.CurrencyAllocations {
		if strings.EqualFold(existing.CurrencyType, allocation.CurrencyType) {
			currentlyAllocated = existing.Allocated
			allocations.CurrencyAllocations[index] = allocation
			found = true
			break
		}
	}

	availability, err := client.GetCopilotCreditsAvailability(ctx, environmentId, allocation.CurrencyType)
	if err != nil {
		return err
	}
	maximumQuantity := availability.AvailableQuantity + float64(currentlyAllocated)
	if float64(allocation.Allocated) > maximumQuantity {
		return fmt.Errorf("requested quantity %d exceeds the %g %s credits available for allocation", allocation.Allocated, maximumQuantity, allocation.CurrencyType)
	}

	if !found {
		allocations.CurrencyAllocations = append(allocations.CurrencyAllocations, allocation)
	}

	return client.putCopilotCreditsAllocations(ctx, environmentId, allocations.CurrencyAllocations)
}

func (client *Client) ResetCopilotCreditsAllocation(ctx context.Context, environmentId, entitlementId string) error {
	unlock := lockCopilotCreditsAllocation(environmentId)
	defer unlock()

	allocations, err := client.GetCopilotCreditsAllocationByEnvironment(ctx, environmentId)
	if err != nil {
		return err
	}

	found := false
	for index, allocation := range allocations.CurrencyAllocations {
		if strings.EqualFold(allocation.CurrencyType, entitlementId) {
			allocations.CurrencyAllocations[index] = defaultCopilotCreditsAllocation(entitlementId)
			found = true
			break
		}
	}
	if !found {
		return nil
	}

	return client.putCopilotCreditsAllocations(ctx, environmentId, allocations.CurrencyAllocations)
}

func (client *Client) putCopilotCreditsAllocations(ctx context.Context, environmentId string, allocations []CopilotCreditsCurrencyAllocationDto) error {
	request := CopilotCreditsAllocationPutDto{
		Scope:                 CopilotCreditsAllocationScopeDto{EnvironmentId: environmentId},
		AllocatedEntitlements: make([]CopilotCreditsEntitlementAllocationDto, 0, len(allocations)),
	}
	for _, allocation := range allocations {
		request.AllocatedEntitlements = append(request.AllocatedEntitlements, CopilotCreditsEntitlementAllocationDto{
			EntitlementId: allocation.CurrencyType,
			Allocation: CopilotCreditsAllocationDto{
				Quantity: allocation.Allocated,
			},
			EnforcementRules: allocation.EnforcementRules,
		})
	}

	apiUrl := &url.URL{
		Scheme: constants.HTTPS,
		Host:   client.Api.GetConfig().Urls.PowerPlatformUrl,
		Path:   "/licensing/allocationsV2",
	}
	values := url.Values{}
	values.Add(constants.API_VERSION_PARAM, "2024-10-01")
	apiUrl.RawQuery = values.Encode()

	_, err := client.Api.Execute(ctx, nil, http.MethodPut, apiUrl.String(), nil, request, []int{http.StatusOK, http.StatusAccepted, http.StatusNoContent}, nil)
	if err != nil && strings.Contains(err.Error(), "TenantPoolLockedByPolicy") {
		return fmt.Errorf("TenantPoolLockedByPolicy: a published environment group rule controls tenant capacity draw for this environment; update and republish the environment group rule, or remove the environment from the group, before applying this allocation: %w", err)
	}
	return err
}

func defaultCopilotCreditsAllocation(entitlementId string) CopilotCreditsCurrencyAllocationDto {
	return CopilotCreditsCurrencyAllocationDto{
		CurrencyType: entitlementId,
		EnforcementRules: []CopilotCreditsEnforcementRuleDto{{
			RuleType: "TenantPool",
			Enabled:  true,
		}},
	}
}
