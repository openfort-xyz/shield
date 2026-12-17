package projecthdl

import (
	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest/api"
	"github.com/openfort-xyz/shield/internal/applications/projectapp"
	"github.com/openfort-xyz/shield/internal/core/domain/provider"
)

type SetProjectDisabledRequest struct {
	APIKey string `json:"api_key"`
}

type CreateProjectRequest struct {
	Name                  string `json:"name"`
	GenerateEncryptionKey bool   `json:"generate_encryption_key,omitempty"`
	Enable2FA             bool   `json:"enable_2fa"`
}

type CreateProjectResponse struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	APIKey         string `json:"api_key"`
	APISecret      string `json:"api_secret"`
	EncryptionPart string `json:"encryption_part,omitempty"`
	Enabled2FA     bool   `json:"enabled_2fa"`
}

type GetProjectResponse struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Enabled2FA bool   `json:"enabled_2fa"`
}

type GenerateOTPRequest struct {
	AuthProvider                string  `json:"auth_provider,omitempty"`
	UserID                      string  `json:"user_id"`
	DangerouslySkipVerification bool    `json:"dangerously_skip_verification"`
	Email                       *string `json:"email"`
	Phone                       *string `json:"phone"`
}

// ParametersValid wants exactly one contact, or none to skip verification.
func (r *GenerateOTPRequest) ParametersValid() bool {
	if r.UserID == "" {
		return false
	}
	if r.DangerouslySkipVerification {
		return r.Email == nil && r.Phone == nil
	}
	return (r.Email != nil) != (r.Phone != nil)
}

type AddProvidersRequest struct {
	Providers struct {
		Openfort *struct {
			PublishableKey string `json:"publishable_key,omitempty"`
		} `json:"openfort,omitempty"`
		Custom *CustomProvider `json:"custom,omitempty"`
	} `json:"providers"`
}

type CustomProvider struct {
	JWK             string           `json:"jwk,omitempty"`
	PEM             string           `json:"pem,omitempty"`
	CookieFieldName *string          `json:"cookie_field_name,omitempty"`
	Audience        *string          `json:"audience,omitempty"`
	Issuer          *string          `json:"issuer,omitempty"`
	KeyType         provider.KeyType `json:"key_type,omitempty"`
}

// config checks the column widths of shld_custom_providers.
func (c *CustomProvider) config() (projectapp.ProviderConfig, error) {
	if tooLong(c.CookieFieldName, 64) {
		return projectapp.ProviderConfig{}, api.ErrCookieFieldNameTooLong
	}
	if tooLong(c.Audience, 255) || tooLong(c.Issuer, 255) {
		return projectapp.ProviderConfig{}, api.ErrProviderClaimTooLong
	}
	return projectapp.ProviderConfig{
		JWK:             c.JWK,
		PEM:             c.PEM,
		KeyType:         c.KeyType,
		CookieFieldName: c.CookieFieldName,
		Audience:        c.Audience,
		Issuer:          c.Issuer,
	}, nil
}

type UpdateProviderRequest struct {
	PublishableKey string `json:"publishable_key,omitempty"`
	CustomProvider
}

type ProviderResponse struct {
	ProviderID string        `json:"provider_id"`
	Type       provider.Type `json:"type"`
}

type ProvidersResponse struct {
	Providers []ProviderResponse `json:"providers"`
}

func toProvidersResponse(providers []*provider.Provider) ProvidersResponse {
	resp := ProvidersResponse{Providers: make([]ProviderResponse, len(providers))}
	for i, prov := range providers {
		resp.Providers[i] = ProviderResponse{ProviderID: prov.ID, Type: prov.Type}
	}
	return resp
}

type GetProviderResponse struct {
	ProviderResponse
	PublishableKey string `json:"publishable_key,omitempty"`
	CustomProvider
}

func toProviderResponse(prov *provider.Provider) GetProviderResponse {
	resp := GetProviderResponse{ProviderResponse: ProviderResponse{ProviderID: prov.ID, Type: prov.Type}}
	switch cfg := prov.Config.(type) {
	case *provider.OpenfortConfig:
		resp.PublishableKey = cfg.PublishableKey
	case *provider.CustomConfig:
		resp.CustomProvider = CustomProvider{
			JWK:             cfg.JWK,
			PEM:             cfg.PEM,
			CookieFieldName: cfg.CookieFieldName,
			Audience:        nonEmpty(cfg.Audience),
			Issuer:          nonEmpty(cfg.Issuer),
			KeyType:         cfg.KeyType,
		}
	}
	return resp
}

func nonEmpty(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

// EncryptionPartBody carries the project's half of the encryption key.
type EncryptionPartBody struct {
	EncryptionPart string `json:"encryption_part"`
}

type RegisterEncryptionSessionRequest struct {
	AuthProvider   string  `json:"auth_provider,omitempty"`
	EncryptionPart string  `json:"encryption_part"`
	UserID         string  `json:"user_id"`
	OTPCode        *string `json:"otp_code"`
}

type RegisterEncryptionSessionResponse struct {
	SessionID string `json:"session_id"`
}

type RotateEncryptionKeyCommitRequest struct {
	EncryptionPart    string `json:"encryption_part"`
	NewEncryptionPart string `json:"new_encryption_part"`
}

type RotationStatus string

const (
	RotationCommitted        RotationStatus = "committed"
	RotationAlreadyCommitted RotationStatus = "already_committed"
	RotationCurrent          RotationStatus = "current"
)

type RotationStatusResponse struct {
	Status RotationStatus `json:"status"`
}

type RotateAPIKeyPrepareResponse struct {
	APIKey string `json:"api_key"`
}

type RotateAPIKeyCommitResponse struct {
	APIKey string         `json:"api_key"`
	Status RotationStatus `json:"status"`
}

type RotateAPISecretPrepareResponse struct {
	APISecret string `json:"api_secret"`
}
