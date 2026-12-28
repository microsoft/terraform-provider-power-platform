// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package environment_group_rule_set

import (
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/microsoft/terraform-provider-power-platform/internal/constants"
	"github.com/microsoft/terraform-provider-power-platform/internal/customerrors"
)

// The rule set and individual rules share a single assignment and policy.
// Serialize discovery through readback across resource instances in this process.
// A bounded lock table avoids retaining group IDs. Collisions simply serialize
// two otherwise independent groups.
var groupPolicyLocks [256]sync.Mutex
var groupPolicySeed = maphash.MakeSeed()

func lockGroupPolicy(group string) func() {
	slot := maphash.String(groupPolicySeed, strings.ToLower(group)) % uint64(len(groupPolicyLocks))
	lock := &groupPolicyLocks[slot]
	lock.Lock()
	return lock.Unlock
}

func (c *Client) policyAssignments(ctx context.Context, id string) ([]ruleAssignmentDto, error) {
	var result ruleAssignmentsResponseDto
	endpoint := c.policyUrl("/governance/ruleBasedPolicies/"+id+"/assignments", url.Values{"includeRuleSetCounts": {"true"}})
	_, err := c.Api.Execute(ctx, nil, http.MethodGet, endpoint, nil, nil, []int{http.StatusOK}, &result)
	if err != nil {
		return nil, fmt.Errorf("checking assignments for policy %s: %w", id, err)
	}
	if result.NextLink != "" || result.Value == nil {
		return nil, fmt.Errorf("incomplete assignments for policy %s", id)
	}
	return result.Value, nil
}

func (c *Client) requireExclusive(ctx context.Context, id, group string) error {
	assignments, err := c.policyAssignments(ctx, id)
	if err != nil {
		return err
	}
	if len(assignments) == 1 {
		a := assignments[0]
		if a.PolicyId == id && strings.EqualFold(a.ResourceId, group) && a.ResourceType == "EnvironmentGroup" && len(a.AssignmentOverrides) == 0 {
			return nil
		}
	}
	return fmt.Errorf("policy %s must be assigned exclusively to group %s without overrides", id, group)
}

func (c *Client) assignedPolicy(ctx context.Context, group, expected string) (*ruleBasedPolicyDto, error) {
	bindings, err := c.listAssignmentsByEnvironmentGroup(ctx, group)
	if err != nil || len(bindings) == 0 {
		return nil, err
	}
	id := bindings[0].PolicyId
	if len(bindings) != 1 || id == "" || expected != "" && expected != id {
		return nil, fmt.Errorf("ambiguous or changed policy assignment for group %s (expected %q, found %q); check ownership before importing", group, expected, id)
	}
	p, err := c.getPolicy(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.Id != id || p.Name == "" || p.RuleSetCount > len(p.RuleSets) {
		return nil, fmt.Errorf("incomplete policy %s", id)
	}
	seen := map[string]bool{}
	for _, rule := range p.RuleSets {
		key := strings.ToLower(rule.Id)
		if seen[key] || key == "" {
			return nil, fmt.Errorf("duplicate or empty rule ID %q in policy %s", rule.Id, id)
		}
		seen[key] = true
	}
	return p, nil
}

// PATCH merges by rule ID. Never submit a stale snapshot of unowned rules.
func (c *Client) patchRule(ctx context.Context, id, name string, rule policyRuleSetDto) error {
	body := ruleBasedPolicyRequestDto{Name: name, RuleSets: []policyRuleSetDto{rule}}
	_, err := c.Api.Execute(ctx, nil, http.MethodPatch, c.policyUrl("/governance/ruleBasedPolicies/"+id, nil), nil, body, []int{http.StatusOK, http.StatusNoContent}, nil)
	if err != nil {
		return fmt.Errorf("patching rule %s on policy %s: %w", rule.Id, id, err)
	}
	return nil
}

// Bind the marker to BOTH service IDs, not just the group or a user-chosen
// policy name. Siblings can still recognize it after the creator is gone.
func ownerSuffix(group, id string) string {
	return "-terraform-rule-" + strings.ToLower(group) + "-" + id
}

func (c *Client) createRulePolicy(ctx context.Context, group string, rule policyRuleSetDto) (string, error) {
	var info struct {
		DisplayName string `json:"displayName"`
	}
	endpoint := url.URL{Scheme: constants.HTTPS, Host: c.Api.GetConfig().Urls.BapiUrl, Path: "/providers/Microsoft.BusinessAppPlatform/environmentGroups/" + group, RawQuery: "api-version=" + constants.BAP_2021_API_VERSION}
	if _, err := c.Api.Execute(ctx, nil, http.MethodGet, endpoint.String(), nil, nil, []int{http.StatusOK}, &info); err != nil {
		return "", err
	}
	// Leave room for the ownership marker even for long display names.
	displayName := []rune(info.DisplayName)
	prefix := string(displayName[:min(24, len(displayName))])
	request := ruleBasedPolicyRequestDto{Name: prefix + "-terraform-rule-" + group, RuleSets: []policyRuleSetDto{rule}}
	var p ruleBasedPolicyDto
	// POST is not idempotent. Don't retry an ambiguous success.
	_, err := c.Api.ExecuteWithoutRetry(ctx, nil, http.MethodPost, c.policyUrl("/governance/ruleBasedPolicies", nil), nil, request, []int{http.StatusOK, http.StatusCreated}, &p)
	if err == nil && p.Id == "" {
		err = errors.New("missing policy ID in response")
	}
	if err != nil {
		return "", fmt.Errorf("creating policy %q; check for an unassigned policy before retrying: %w", request.Name, err)
	}
	name := prefix + ownerSuffix(group, p.Id)
	err = c.patchRule(ctx, p.Id, name, rule)
	if err == nil {
		_, err = c.createEnvironmentGroupAssignment(ctx, p.Id, group)
	}
	if err != nil {
		cleanup := c.deleteUnassigned(ctx, p.Id, request.Name, name, rule.Id)
		return "", errors.Join(fmt.Errorf("initializing policy %s: %w", p.Id, err), cleanup)
	}
	return p.Id, nil
}

// Re-check scope and contents even after a successful detach or a failed
// assignment request: the server may have committed despite a transport error.
func (c *Client) deleteUnassigned(ctx context.Context, id, original, marked, rule string) error {
	p, err := c.getPolicy(ctx, id)
	if errors.Is(err, customerrors.ErrObjectNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	assignments, err := c.policyAssignments(ctx, id)
	if err != nil {
		return err
	}
	if len(assignments) != 0 || p.Id != id || (p.Name != original && p.Name != marked) || len(p.RuleSets) != 1 || p.RuleSetCount > 1 || p.RuleSets[0].Id != rule {
		return fmt.Errorf("policy %s changed or is assigned; refusing cleanup", id)
	}
	return c.deletePolicy(ctx, id)
}
