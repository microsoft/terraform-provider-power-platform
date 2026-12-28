// Copyright (c) Microsoft Corporation.
// Licensed under the MIT license.

package languages

type provisionedLanguagesDto struct {
	Codes []int64 `json:"RetrieveProvisionedLanguages"`
}

type provisionLanguageDto struct {
	Language int64 `json:"Language"`
}

type provisionLanguageResponseDto struct {
	AsyncOperationID string `json:"AsyncOperationId"`
}

type pendingLanguagesDto struct {
	Value []provisionLanguageResponseDto `json:"value"`
}

type languageOperationDto struct {
	State  *int `json:"statecode"`
	Status *int `json:"statuscode"`
}

type deprovisionLanguageDto struct {
	Language            int64 `json:"Language"`
	CleanupLanguageRows bool  `json:"CleanupLanguageRows"`
}

type languagesArrayDto struct {
	Value []languageDto `json:"value"`
}
type languageDto struct {
	Name       string                `json:"name"`
	ID         string                `json:"id"`
	Type       string                `json:"type"`
	Properties languagePropertiesDto `json:"properties"`
}

type languagePropertiesDto struct {
	LocaleID        int64  `json:"localeId"`
	LocalizedName   string `json:"localizedName"`
	DisplayName     string `json:"displayName"`
	IsTenantDefault bool   `json:"isTenantDefault"`
}
