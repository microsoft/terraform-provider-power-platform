// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package licensing

type billingPolicyCreateDto struct {
	Location          string               `json:"location"`
	Name              string               `json:"name"`
	Status            string               `json:"status"`
	BillingInstrument BillingInstrumentDto `json:"billingInstrument"`
}

type BillingInstrumentDto struct {
	Id             string `json:"id,omitempty"`
	ResourceGroup  string `json:"resourceGroup"`
	SubscriptionId string `json:"subscriptionId"`
}

type BillingPolicyDto struct {
	Id                string               `json:"id"`
	Name              string               `json:"name"`
	TenantType        string               `json:"type"`
	Status            string               `json:"status"`
	Location          string               `json:"location"`
	BillingInstrument BillingInstrumentDto `json:"billingInstrument"`
	CreatedOn         string               `json:"createdOn"`
	CreatedBy         PrincipalDto         `json:"createdBy"`
	LastModifiedOn    string               `json:"lastModifiedOn"`
	LastModifiedBy    PrincipalDto         `json:"lastModifiedBy"`
}

type BillingPolicyArrayDto struct {
	Value []BillingPolicyDto `json:"value"`
}

type BillingPolicyUpdateDto struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

type PrincipalDto struct {
	Id            string `json:"id"`
	PrincipalType string `json:"type"`
}

type BillingPolicyEnvironmentsArrayDto struct {
	EnvironmentIds []string `json:"environmentIds"`
}

type BillingPolicyEnvironmentsDto struct {
	BillingPolicyId string `json:"billingPolicyId"`
	EnvironmentId   string `json:"environmentId"`
}

type BillingPolicyEnvironmentsArrayResponseDto struct {
	Value []BillingPolicyEnvironmentsDto `json:"value"`
}

type CopilotCreditsAllocationScopeDto struct {
	EnvironmentId string `json:"environmentId"`
}

type CopilotCreditsAllocationDto struct {
	Quantity int64 `json:"quantity"`
}

type CopilotCreditsEnforcementRuleDto struct {
	RuleType string `json:"ruleType"`
	Enabled  bool   `json:"enabled"`
}

type CopilotCreditsEntitlementAllocationDto struct {
	EntitlementId    string                             `json:"entitlementId"`
	Allocation       CopilotCreditsAllocationDto        `json:"allocation"`
	EnforcementRules []CopilotCreditsEnforcementRuleDto `json:"enforcementRules"`
}

type CopilotCreditsAllocationPutDto struct {
	Scope                 CopilotCreditsAllocationScopeDto         `json:"scope"`
	AllocatedEntitlements []CopilotCreditsEntitlementAllocationDto `json:"allocatedEntitlements"`
}

type CopilotCreditsAllocationByEnvironmentDto struct {
	EnvironmentId       string                                `json:"environmentId"`
	CurrencyAllocations []CopilotCreditsCurrencyAllocationDto `json:"currencyAllocations"`
}

type CopilotCreditsCurrencyAllocationDto struct {
	Allocated        int64                              `json:"allocated"`
	CurrencyType     string                             `json:"currencyType"`
	EnforcementRules []CopilotCreditsEnforcementRuleDto `json:"enforcementRules"`
}

type CopilotCreditsAvailabilityDto struct {
	EntitlementAllocationsAvailable []CopilotCreditsEntitlementAvailabilityDto `json:"entitlementAllocationsAvailable"`
}

type CopilotCreditsEntitlementAvailabilityDto struct {
	EntitlementId     string  `json:"entitlementId"`
	AvailableQuantity float64 `json:"availableQuantity"`
	Unit              string  `json:"unit"`
}
