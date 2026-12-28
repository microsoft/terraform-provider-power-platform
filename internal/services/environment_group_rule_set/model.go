// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package environment_group_rule_set

import (
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type environmentGroupRuleModel struct {
	// Only carried from create readback to private state, never adopted on refresh or import.
	CreatedPolicyName string               `tfsdk:"-"`
	ID                types.String         `tfsdk:"id"`
	GroupID           types.String         `tfsdk:"environment_group_id"`
	RuleID            types.String         `tfsdk:"rule_id"`
	Version           types.String         `tfsdk:"version"`
	Inputs            jsontypes.Normalized `tfsdk:"inputs"`
	PolicyID          types.String         `tfsdk:"policy_id"`
}

func (m environmentGroupRuleModel) identity() string {
	return m.GroupID.ValueString() + "/" + m.RuleID.ValueString()
}
