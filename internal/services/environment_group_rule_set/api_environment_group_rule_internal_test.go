// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package environment_group_rule_set

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/config"
	"github.com/stretchr/testify/require"
)

const testGroup = "00000000-0000-0000-0000-000000000001"
const testPolicy = "00000000-0000-0000-0000-000000000002"

type ruleService struct {
	policy           ruleBasedPolicyDto
	bindings         []ruleAssignmentDto
	posts            int
	rejectAssignment bool
}

func mockRules(t *testing.T) (*environmentGroupRuleResource, *ruleService) {
	t.Helper()
	httpmock.Activate()
	t.Cleanup(httpmock.DeactivateAndReset)
	cfg := &config.ProviderConfig{TestMode: true, Urls: config.ProviderConfigUrls{BapiUrl: "api.bap.microsoft.com", PowerAppsScope: "apps", PowerPlatformUrl: "api.powerplatform.com", PowerPlatformScope: "platform"}}
	server := &ruleService{bindings: []ruleAssignmentDto{}}
	httpmock.RegisterNoResponder(server.respond)
	return &environmentGroupRuleResource{client: Client{Api: api.NewApiClientBase(cfg, api.NewAuthBase(cfg))}}, server
}

func (s *ruleService) respond(req *http.Request) (*http.Response, error) {
	const root = "/governance/ruleBasedPolicies"
	const p = root + "/" + testPolicy
	const group = "/environmentGroups/" + testGroup + "/assignments"
	switch req.Method + " " + req.URL.Path {
	case "GET /providers/Microsoft.BusinessAppPlatform/environmentGroups/" + testGroup:
		return httpmock.NewStringResponse(200, `{"displayName":"test"}`), nil
	case "GET " + root + group, "GET " + p + "/assignments":
		return httpmock.NewJsonResponse(200, ruleAssignmentsResponseDto{Value: s.bindings})
	case "GET " + p:
		return httpmock.NewJsonResponse(200, s.policy)
	case "POST " + p + group:
		if s.rejectAssignment {
			return httpmock.NewStringResponse(400, `{"error":{"message":"rejected"}}`), nil
		}
		s.bindings = []ruleAssignmentDto{{PolicyId: testPolicy, ResourceId: testGroup, ResourceType: "EnvironmentGroup"}}
		return httpmock.NewJsonResponse(201, s.bindings[0])
	case "DELETE " + p + group:
		s.bindings = []ruleAssignmentDto{}
	case "DELETE " + p:
		s.policy = ruleBasedPolicyDto{}
	case "POST " + root, "PATCH " + p, "PATCH " + p + "/removeRule":
		var body ruleBasedPolicyRequestDto
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			return nil, err
		}
		if len(body.RuleSets) != 1 {
			return nil, errors.New("expected single-rule payload")
		}
		rule := body.RuleSets[0]
		if rule.Id == "Unsupported" {
			return httpmock.NewStringResponse(400, `{"error":{"code":"UnsupportedRule","message":"UnsupportedRule"}}`), nil
		}
		if req.Method == http.MethodPost {
			s.posts++
			s.policy.Id = testPolicy
		}
		s.policy.Name = body.Name
		for i, r := range s.policy.RuleSets {
			if r.Id == rule.Id {
				s.policy.RuleSets = append(s.policy.RuleSets[:i], s.policy.RuleSets[i+1:]...)
				break
			}
		}
		if req.URL.Path != p+"/removeRule" {
			s.policy.RuleSets = append(s.policy.RuleSets, rule)
		}
		return httpmock.NewJsonResponse(200, s.policy)
	default:
		return nil, fmt.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
	}
	return httpmock.NewStringResponse(204, ""), nil
}

func rulePlan(id string) environmentGroupRuleModel {
	return environmentGroupRuleModel{GroupID: types.StringValue(testGroup), RuleID: types.StringValue(id), Version: types.StringValue("1.0"), Inputs: jsontypes.NewNormalizedValue(`{"flag":false, "count":9007199254740993, "values":["hello",null,1]}`)}
}

func TestUnitEnvironmentGroupRuleResource_Concurrent(t *testing.T) {
	ctx := context.Background()
	r, s := mockRules(t)
	plans := []environmentGroupRuleModel{rulePlan("FutureA"), rulePlan("FutureB")}
	var wg sync.WaitGroup
	errs := make([]error, len(plans))
	for i := range plans {
		wg.Go(func() { errs[i] = r.apply(ctx, &plans[i], "") })
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	require.Equal(t, 1, s.posts)
	require.Len(t, s.policy.RuleSets, 2)
	for _, plan := range plans {
		require.Equal(t, testPolicy, plan.PolicyID.ValueString())
		require.Contains(t, plan.Inputs.ValueString(), "9007199254740993")
		require.JSONEq(t, rulePlan("").Inputs.ValueString(), plan.Inputs.ValueString())
	}
	first := s.policy.RuleSets[0].Id
	if plans[0].RuleID.ValueString() != first {
		plans[0], plans[1] = plans[1], plans[0]
	}
	duplicate := rulePlan(first)
	require.ErrorContains(t, r.apply(ctx, &duplicate, ""), "second owner")
	require.NoError(t, r.remove(ctx, plans[0]))
	require.Len(t, s.policy.RuleSets, 1)
	require.Equal(t, plans[1].RuleID.ValueString(), s.policy.RuleSets[0].Id)
	require.NoError(t, r.remove(ctx, plans[1]))
	require.Empty(t, s.bindings)
	require.Empty(t, s.policy.Id)
}

func TestUnitEnvironmentGroupRuleResource_Adoption(t *testing.T) {
	ctx := context.Background()
	r, s := mockRules(t)
	s.bindings = []ruleAssignmentDto{{PolicyId: testPolicy, ResourceId: testGroup, ResourceType: "EnvironmentGroup"}}
	other := policyRuleSetDto{Id: "Other", Version: "2", Inputs: map[string]any{"enabled": true}}
	s.policy = ruleBasedPolicyDto{Id: testPolicy, Name: "existing", RuleSets: []policyRuleSetDto{other}}
	plan := rulePlan("Unsupported")
	require.ErrorContains(t, r.apply(ctx, &plan, ""), "UnsupportedRule")
	plan = rulePlan("NewRule")
	require.NoError(t, r.apply(ctx, &plan, ""))
	plan.Inputs = jsontypes.NewNormalizedValue(`{"new": true}`)
	require.NoError(t, r.apply(ctx, &plan, testPolicy))
	require.Equal(t, other, s.policy.RuleSets[0])
	s.policy.RuleSets[1].Version = "3"
	found, err := r.refresh(ctx, &plan)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "3", plan.Version.ValueString())
	s.bindings[0].ResourceId = "other"
	require.ErrorContains(t, r.remove(ctx, plan), "exclusively")
	s.bindings[0].ResourceId = testGroup
	s.bindings[0].PolicyId = "replacement"
	require.ErrorContains(t, r.remove(ctx, plan), "changed")
	s.bindings[0].PolicyId = testPolicy
	s.policy.RuleSets = s.policy.RuleSets[1:]
	require.NoError(t, r.remove(ctx, plan))
	require.Empty(t, s.policy.RuleSets)
	require.Equal(t, "existing", s.policy.Name)
	require.Len(t, s.bindings, 1)
	found, err = r.refresh(ctx, &plan)
	require.NoError(t, err)
	require.False(t, found)
}

func TestUnitEnvironmentGroupRuleResource_AssignmentFailure(t *testing.T) {
	r, s := mockRules(t)
	s.rejectAssignment = true
	plan := rulePlan("FutureRule")
	require.ErrorContains(t, r.apply(context.Background(), &plan, ""), "assignment")
	require.Empty(t, s.policy.Id)
	require.Empty(t, s.bindings)
}
