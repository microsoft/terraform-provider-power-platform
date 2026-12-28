// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package languages

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/terraform-provider-power-platform/internal/api"
	"github.com/microsoft/terraform-provider-power-platform/internal/constants"
	"github.com/microsoft/terraform-provider-power-platform/internal/customerrors"
	"github.com/microsoft/terraform-provider-power-platform/internal/helpers"
	"github.com/microsoft/terraform-provider-power-platform/internal/services/environment"
)

var errLanguageTargetGone = errors.New("no longer an additional Dataverse language")

// The service reports either "None" or an empty databaseType. The latter
// is indistinguishable from an omitted field on a partial response, so also
// require the management state of a ready, unlinked environment.
func databaseAbsent(props *environment.EnviromentPropertiesDto) bool {
	if props.LinkedEnvironmentMetadata != nil || props.ProvisioningState != "Succeeded" {
		return false
	}
	return props.DatabaseType == "None" || (props.DatabaseType == "" &&
		props.States != nil && props.States.Management != nil && props.States.Management.Id == "Ready")
}

// Resolve the base language on every operation, including import and destroy.
// Missing or partial metadata during database provisioning is not proof of drift.
func (c *client) languageTarget(ctx context.Context, id string, code int64) (string, *environment.EnvironmentDto, error) {
	environments := environment.NewEnvironmentClient(c.Api)
	env, err := environments.GetEnvironment(ctx, id)
	if err != nil {
		return "", nil, err
	}
	props := env.Properties
	metadata := props.LinkedEnvironmentMetadata
	if databaseAbsent(props) {
		return "", nil, fmt.Errorf("environment %s requires Dataverse: %w", id, errLanguageTargetGone)
	}
	if metadata == nil || metadata.InstanceURL == "" {
		return "", nil, fmt.Errorf("environment %s requires Dataverse with complete metadata", id)
	}
	if metadata.BaseLanguage <= 0 {
		return "", nil, errors.New("could not determine the Dataverse base language")
	}
	instance, err := url.Parse(metadata.InstanceURL)
	if err != nil || instance.Scheme != constants.HTTPS || instance.Host == "" {
		return "", nil, errors.New("invalid Dataverse instance URL")
	}
	if int64(metadata.BaseLanguage) == code {
		if props.ProvisioningState != "" && props.ProvisioningState != "Succeeded" {
			return "", nil, fmt.Errorf("cannot confirm base language while environment is %s", props.ProvisioningState)
		}
		return "", nil, fmt.Errorf("cannot manage base language %d: %w", code, errLanguageTargetGone)
	}
	return strings.ToLower(instance.Host), env, nil
}

// The single-environment response can omit macroRegion. In macro-region
// mode the location is a datacenter, not a valid language catalog key.
// Geographies overlap, so only use a value reported for this environment.
func (c *client) languageLocation(ctx context.Context, id string, env *environment.EnvironmentDto) (string, error) {
	if env.MacroRegion != "" {
		return env.MacroRegion, nil
	}
	environments := environment.NewEnvironmentClient(c.Api)
	locations, err := environments.GetLocations(ctx)
	if err != nil {
		return "", fmt.Errorf("checking tenant provisioning mode: %w", err)
	}
	if locations.TenantProvisioningMode != "macroRegion" {
		if env.Location == "" {
			return "", errors.New("missing environment location")
		}
		return env.Location, nil
	}
	all, err := environments.GetEnvironments(ctx)
	if err != nil {
		return "", fmt.Errorf("resolving environment macro region: %w", err)
	}
	for _, candidate := range all {
		if strings.EqualFold(candidate.Name, id) && candidate.MacroRegion != "" {
			return candidate.MacroRegion, nil
		}
	}
	return "", fmt.Errorf("cannot determine macro region for environment %s from datacenter %q", id, env.Location)
}

func (c *client) installed(ctx context.Context, host string, code int64) (bool, error) {
	codes, err := c.provisionedLanguages(ctx, host)
	return slices.Contains(codes, code), err
}

func (c *client) provisionedLanguages(ctx context.Context, host string) ([]int64, error) {
	endpoint := helpers.BuildApiUrl(host, constants.DATAVERSE_API_PATH+"RetrieveProvisionedLanguages()", nil)
	var list provisionedLanguagesDto
	_, err := c.Api.Execute(ctx, nil, http.MethodGet, endpoint, nil, nil, []int{http.StatusOK}, &list)
	if err != nil {
		return nil, fmt.Errorf("RetrieveProvisionedLanguages: %w", err)
	}
	// A valid response includes at least the base language. Don't mistake a malformed
	// response for drift: provisioning an installed language starts a full reinstall.
	if len(list.Codes) == 0 {
		return nil, errors.New("RetrieveProvisionedLanguages returned no language codes")
	}
	return list.Codes, nil
}

func (c *client) ensureLanguage(ctx context.Context, plan ResourceModel) error {
	code := plan.LanguageCode.ValueInt64()
	id := plan.EnvironmentID.ValueString()
	host, env, err := c.languageTarget(ctx, id, code)
	if err != nil {
		return err
	}
	location, err := c.languageLocation(ctx, id, env)
	if err != nil {
		return err
	}
	available, err := c.GetLanguagesByLocation(ctx, location)
	if err != nil {
		return fmt.Errorf("listing available languages: %w", err)
	}
	if !slices.ContainsFunc(available.Value, func(l languageDto) bool { return l.Properties.LocaleID == code }) {
		return fmt.Errorf("language %d is not available in %s", code, location)
	}
	return c.provisionWhenIdle(ctx, host, plan)
}

func (c *client) submitLanguage(ctx context.Context, host string, plan ResourceModel, job *installation) error {
	code := plan.LanguageCode.ValueInt64()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Neither Dataverse action is safe to replay after an ambiguous response.
	endpoint := helpers.BuildApiUrl(host, constants.DATAVERSE_API_PATH+"ProvisionLanguageAsync", nil)
	var result provisionLanguageResponseDto
	// Dataverse can return 202 Accepted with the job ID, not just 200 OK.
	_, err := c.Api.ExecuteWithoutRetry(ctx, nil, http.MethodPost, endpoint, nil, provisionLanguageDto{Language: code}, []int{http.StatusOK, http.StatusAccepted}, &result)
	if err != nil {
		if ambiguousSubmission(err) {
			job.code = code
		}
		return fmt.Errorf("ProvisionLanguageAsync: %w", err)
	}
	job.code = code
	operationID, err := uuid.Parse(result.AsyncOperationID)
	if err != nil || operationID == uuid.Nil {
		return errors.New("ProvisionLanguageAsync did not return a valid AsyncOperationId; check Dataverse before retrying")
	}
	job.id = operationID.String()
	if !plan.WaitForCompletion.ValueBool() {
		return nil
	}
	return c.waitForSubmission(ctx, host, job)
}

// A pre-send failure or a definitive rejection cannot have started a job.
func ambiguousSubmission(err error) bool {
	var sent api.RequestSentError
	var status customerrors.UnexpectedHttpStatusCodeError
	if errors.As(err, &status) {
		return status.StatusCode < http.StatusBadRequest ||
			status.StatusCode == http.StatusRequestTimeout ||
			status.StatusCode == http.StatusTooManyRequests ||
			status.StatusCode == constants.HTTP_STATUS_CLIENT_CLOSED_REQUEST ||
			status.StatusCode >= http.StatusInternalServerError
	}
	return errors.As(err, &sent)
}

func (c *client) pendingLanguage(ctx context.Context, host string) (string, error) {
	return c.findLanguageJob(ctx, host, url.Values{
		"$filter": {fmt.Sprintf("name eq 'ProvisionLanguage' and statecode ne %d", constants.DATAVERSE_ASYNC_OPERATION_STATE_COMPLETED)},
	})
}

// After a provider restart the in-memory submission is gone. Check for jobs
// that just left the pending set while the installed list may still be stale.
func (c *client) recentLanguage(ctx context.Context, host string) (string, error) {
	since := time.Now().UTC().Add(-constants.ENVIRONMENT_LANGUAGE_POLL_INTERVAL * constants.ENVIRONMENT_LANGUAGE_VISIBILITY_MAX_RETRIES)
	return c.findLanguageJob(ctx, host, url.Values{
		"$filter": {fmt.Sprintf("name eq 'ProvisionLanguage' and statecode eq %d and statuscode eq %d and completedon ge %s",
			constants.DATAVERSE_ASYNC_OPERATION_STATE_COMPLETED, constants.DATAVERSE_ASYNC_OPERATION_STATUS_SUCCEEDED, since.Format(time.RFC3339))},
		"$orderby": {"completedon desc"},
	})
}

func (c *client) findLanguageJob(ctx context.Context, host string, query url.Values) (string, error) {
	query.Set("$select", "asyncoperationid")
	query.Set("$top", "1")
	endpoint := helpers.BuildApiUrl(host, constants.DATAVERSE_API_PATH+"asyncoperations", query)
	var jobs pendingLanguagesDto
	_, err := c.Api.Execute(ctx, nil, http.MethodGet, endpoint, nil, nil, []int{http.StatusOK}, &jobs)
	if err != nil {
		return "", fmt.Errorf("checking for language installations: %w", err)
	}
	if jobs.Value == nil {
		return "", errors.New("missing asyncoperations result")
	}
	if len(jobs.Value) == 0 {
		return "", nil
	}
	id, err := uuid.Parse(jobs.Value[0].AsyncOperationID)
	if err != nil || id == uuid.Nil {
		return "", errors.New("invalid language operation ID")
	}
	return id.String(), nil
}

// Check the exact submission, not the collection: a missing job or a stale
// installed list is not evidence of failure.
func (c *client) languageJobSucceeded(ctx context.Context, host, operationID string) (bool, error) {
	endpoint := helpers.BuildApiUrl(host, constants.DATAVERSE_API_PATH+"asyncoperations("+operationID+")", url.Values{"$select": {"statecode,statuscode"}})
	var operation languageOperationDto
	_, err := c.Api.Execute(ctx, nil, http.MethodGet, endpoint, nil, nil, []int{http.StatusOK}, &operation)
	if err != nil {
		return false, fmt.Errorf("reading operation %s: %w", operationID, err)
	}
	if operation.State == nil || operation.Status == nil {
		return false, fmt.Errorf("operation %s returned incomplete status", operationID)
	}
	if *operation.State != constants.DATAVERSE_ASYNC_OPERATION_STATE_COMPLETED {
		return false, nil
	}
	switch *operation.Status {
	case constants.DATAVERSE_ASYNC_OPERATION_STATUS_SUCCEEDED:
		return true, nil
	case constants.DATAVERSE_ASYNC_OPERATION_STATUS_FAILED:
		return false, fmt.Errorf("operation %s %w", operationID, errLanguageFailed)
	case constants.DATAVERSE_ASYNC_OPERATION_STATUS_CANCELED:
		return false, fmt.Errorf("operation %s %w", operationID, errLanguageCanceled)
	default:
		return false, fmt.Errorf("operation %s completed with unexpected status %d", operationID, *operation.Status)
	}
}

func languageJobNotFound(err error) bool {
	var status customerrors.UnexpectedHttpStatusCodeError
	return errors.As(err, &status) && status.StatusCode == http.StatusNotFound
}

func (c *client) waitForLanguage(ctx context.Context, host, operationID string, code int64) error {
	// A newly queued job may not be readable immediately. Only tolerate
	// not-found during initial visibility, never after seeing the operation.
	visible := false
	for attempt := 0; ; attempt++ {
		succeeded, err := c.languageJobSucceeded(ctx, host, operationID)
		if err != nil {
			if visible || attempt >= constants.ENVIRONMENT_LANGUAGE_VISIBILITY_MAX_RETRIES || !languageJobNotFound(err) {
				return err
			}
		} else if succeeded {
			return c.confirmLanguage(ctx, host, code)
		} else {
			visible = true
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for operation %s: %w; check Dataverse before retrying", operationID, ctx.Err())
		case <-time.After(constants.ENVIRONMENT_LANGUAGE_POLL_INTERVAL):
		}
	}
}

// The provisioned list can lag the job. Give it a minute to converge without
// waiting the entire create timeout on a recovered job for a different LCID.
func (c *client) confirmLanguage(ctx context.Context, host string, code int64) error {
	for attempt := 0; ; attempt++ {
		installed, err := c.installed(ctx, host, code)
		if err != nil || installed {
			return err
		}
		if attempt >= constants.ENVIRONMENT_LANGUAGE_VISIBILITY_MAX_RETRIES {
			return fmt.Errorf("installation completed but language %d is %w; check Dataverse before applying again", code, errLanguageNotVisible)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("confirming language %d: %w", code, ctx.Err())
		case <-time.After(constants.ENVIRONMENT_LANGUAGE_POLL_INTERVAL):
		}
	}
}

func (c *client) removeLanguage(ctx context.Context, host string, code int64, cleanup bool) error {
	endpoint := helpers.BuildApiUrl(host, constants.DATAVERSE_API_PATH+"DeprovisionLanguage", nil)
	body := deprovisionLanguageDto{Language: code, CleanupLanguageRows: cleanup}
	_, err := c.Api.ExecuteWithoutRetry(ctx, nil, http.MethodPost, endpoint, nil, body, []int{http.StatusNoContent}, nil)
	return err
}
