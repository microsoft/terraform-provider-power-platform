// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package data_record

import (
	"context"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/jarcoal/httpmock"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/config"
	"github.com/stretchr/testify/require"
)

const (
	modifyPlanTestEnvironmentId = "00000000-0000-0000-0000-000000000001"
	modifyPlanTestRecordId      = "00000000-0000-0000-0000-000000000010"
	modifyPlanTestOtherRecordId = "00000000-0000-0000-0000-000000000020"
)

func TestUnitDataRecordResource_ModifyPlan_PrimaryIdColumn(t *testing.T) {
	tests := []struct {
		name               string
		recordId           string
		priorColumns       map[string]attr.Value
		plannedColumns     map[string]attr.Value
		plannedAsMap       bool
		wantReplace        bool
		wantEntityDefCalls int
	}{
		{
			name:               "setting the primary id to another guid replaces the record",
			priorColumns:       map[string]attr.Value{"firstname": types.StringValue("John")},
			plannedColumns:     map[string]attr.Value{"firstname": types.StringValue("John"), "contactid": types.StringValue(modifyPlanTestOtherRecordId)},
			wantReplace:        true,
			wantEntityDefCalls: 1,
		},
		{
			name:               "changing the primary id from one guid to another replaces the record",
			priorColumns:       map[string]attr.Value{"contactid": types.StringValue(modifyPlanTestRecordId)},
			plannedColumns:     map[string]attr.Value{"contactid": types.StringValue(modifyPlanTestOtherRecordId)},
			wantReplace:        true,
			wantEntityDefCalls: 1,
		},
		{
			name:               "a primary id known only after apply replaces the record",
			priorColumns:       map[string]attr.Value{"firstname": types.StringValue("John")},
			plannedColumns:     map[string]attr.Value{"firstname": types.StringValue("John"), "contactid": types.StringUnknown()},
			wantReplace:        true,
			wantEntityDefCalls: 1,
		},
		{
			name:               "the record's own id in another letter case updates in place",
			recordId:           "00000000-0000-0000-0000-00000000000a",
			priorColumns:       map[string]attr.Value{"firstname": types.StringValue("John")},
			plannedColumns:     map[string]attr.Value{"firstname": types.StringValue("Jane"), "contactid": types.StringValue("{00000000-0000-0000-0000-00000000000A}")},
			wantReplace:        false,
			wantEntityDefCalls: 0,
		},
		{
			name:               "a guid in a column that is not the primary id updates in place",
			priorColumns:       map[string]attr.Value{"firstname": types.StringValue("John")},
			plannedColumns:     map[string]attr.Value{"firstname": types.StringValue("John"), "externaluseridentifier": types.StringValue(modifyPlanTestOtherRecordId)},
			wantReplace:        false,
			wantEntityDefCalls: 1,
		},
		{
			name:               "a typed map setting the primary id to another guid replaces the record",
			priorColumns:       map[string]attr.Value{"firstname": types.StringValue("John")},
			plannedColumns:     map[string]attr.Value{"firstname": types.StringValue("John"), "contactid": types.StringValue(modifyPlanTestOtherRecordId)},
			plannedAsMap:       true,
			wantReplace:        true,
			wantEntityDefCalls: 1,
		},
		{
			name:               "a typed map keeping the record's own id updates in place",
			priorColumns:       map[string]attr.Value{"firstname": types.StringValue("John")},
			plannedColumns:     map[string]attr.Value{"firstname": types.StringValue("Jane"), "contactid": types.StringValue(modifyPlanTestRecordId)},
			plannedAsMap:       true,
			wantReplace:        false,
			wantEntityDefCalls: 0,
		},
		{
			name:               "ordinary column changes update in place without a lookup",
			priorColumns:       map[string]attr.Value{"firstname": types.StringValue("John")},
			plannedColumns:     map[string]attr.Value{"firstname": types.StringValue("Jane"), "annualincome": types.Float64Value(1234.56)},
			wantReplace:        false,
			wantEntityDefCalls: 0,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			httpmock.Activate()
			defer httpmock.DeactivateAndReset()
			entityDefCalls := registerModifyPlanTestResponders()

			recordId := test.recordId
			if recordId == "" {
				recordId = modifyPlanTestRecordId
			}

			r := newModifyPlanTestResource()
			resp := runModifyPlan(t, r, recordId, test.priorColumns, test.plannedColumns, test.plannedAsMap)

			require.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)
			if test.wantReplace {
				require.Contains(t, resp.RequiresReplace, path.Root("columns"))
			} else {
				require.Empty(t, resp.RequiresReplace)
			}
			require.Equal(t, test.wantEntityDefCalls, *entityDefCalls)
		})
	}
}

func newModifyPlanTestResource() *DataRecordResource {
	cfg := &config.ProviderConfig{
		TestMode: true,
		Urls: config.ProviderConfigUrls{
			BapiUrl:        "api.bap.microsoft.com",
			PowerAppsUrl:   "api.bap.microsoft.com",
			PowerAppsScope: "scope",
		},
	}
	r, ok := NewDataRecordResource().(*DataRecordResource)
	if !ok {
		panic("NewDataRecordResource did not return a *DataRecordResource")
	}
	r.ProviderTypeName = "powerplatform"
	r.DataRecordClient = newDataRecordClient(api.NewApiClientBase(cfg, api.NewAuthBase(cfg)))
	return r
}

func registerModifyPlanTestResponders() *int {
	httpmock.RegisterNoResponder(httpmock.NewNotFoundResponder(nil))

	httpmock.RegisterResponder("GET", `https://api.bap.microsoft.com/providers/Microsoft.BusinessAppPlatform/scopes/admin/environments/00000000-0000-0000-0000-000000000001?api-version=2023-06-01`,
		func(req *http.Request) (*http.Response, error) {
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resource/Validate_Update/get_environment_00000000-0000-0000-0000-000000000001.json").String()), nil
		})

	entityDefCalls := 0
	httpmock.RegisterResponder("GET", `https://00000000-0000-0000-0000-000000000001.crm4.dynamics.com/api/data/v9.2/EntityDefinitions%28LogicalName=%27contact%27%29#$select=PrimaryIdAttribute,LogicalCollectionName`,
		func(req *http.Request) (*http.Response, error) {
			entityDefCalls++
			return httpmock.NewStringResponse(http.StatusOK, httpmock.File("tests/resource/Validate_Update/get_entitydefinition_contact.json").String()), nil
		})

	return &entityDefCalls
}

func runModifyPlan(t *testing.T, r *DataRecordResource, recordId string, priorColumns, plannedColumns map[string]attr.Value, plannedAsMap bool) *resource.ModifyPlanResponse {
	t.Helper()
	ctx := context.Background()

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	s := schemaResp.Schema

	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, modifyPlanTestModel(types.StringValue(recordId), priorColumns, false)).HasError())

	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	require.False(t, plan.Set(ctx, modifyPlanTestModel(types.StringValue(recordId), plannedColumns, plannedAsMap)).HasError())

	resp := &resource.ModifyPlanResponse{Plan: plan}
	modifier, ok := resource.Resource(r).(resource.ResourceWithModifyPlan)
	require.True(t, ok, "the data record resource does not modify its plan")
	modifier.ModifyPlan(ctx, resource.ModifyPlanRequest{State: state, Plan: plan, Config: tfsdk.Config{Schema: s, Raw: plan.Raw}}, resp)
	return resp
}

// modifyPlanTestModel builds a record whose columns are an object or, with asMap, a map(string)
// as a map(string) variable or tomap(...) produces.
func modifyPlanTestModel(id types.String, columns map[string]attr.Value, asMap bool) *DataRecordResourceModel {
	columnTypes := make(map[string]attr.Type, len(columns))
	for key, value := range columns {
		columnTypes[key] = value.Type(context.Background())
	}
	columnsValue := types.DynamicValue(types.ObjectValueMust(columnTypes, columns))
	if asMap {
		columnsValue = types.DynamicValue(types.MapValueMust(types.StringType, columns))
	}

	return &DataRecordResourceModel{
		Timeouts: timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
			"create": types.StringType,
			"read":   types.StringType,
			"update": types.StringType,
			"delete": types.StringType,
		})},
		DisableOnDestroy:            types.BoolValue(false),
		RelationshipRemovalBehavior: types.StringNull(),
		Id:                          id,
		EnvironmentId:               types.StringValue(modifyPlanTestEnvironmentId),
		TableLogicalName:            types.StringValue("contact"),
		Columns:                     columnsValue,
	}
}
