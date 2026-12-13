package projecthdl

type SetProjectDisabledRequest struct {
	APIKey string `json:"api_key"`
}

type CreateProjectRequest struct {
	Name                  string `json:"name"`
	GenerateEncryptionKey bool   `json:"generate_encryption_key,omitempty"`
	Enable2FA             *bool  `json:"enable_2fa"`
}

type GenerateOTPRequest struct {
	AuthProvider                string  `json:"auth_provider,omitempty"`
	UserID                      string  `json:"user_id"`
	DangerouslySkipVerification bool    `json:"dangerously_skip_verification"`
	Email                       *string `json:"email"`
	Phone                       *string `json:"phone"`
}

func (r *GenerateOTPRequest) ParametersValid() bool {
	if r.UserID == "" {
		return false
	}

	hasEmail := r.Email != nil
	hasPhone := r.Phone != nil
	hasContact := hasEmail || hasPhone

	if r.DangerouslySkipVerification {
		return !hasContact // skip verification requires no contact method
	}

	return hasEmail != hasPhone // exactly one contact method required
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

type AddProvidersRequest struct {
	Providers ProvidersRequest `json:"providers"`
}

type ProvidersRequest struct {
	Openfort *OpenfortProvider `json:"openfort,omitempty"`
	Custom   *CustomProvider   `json:"custom,omitempty"`
}

type OpenfortProvider struct {
	ProviderID     string `json:"provider_id,omitempty"`
	PublishableKey string `json:"publishable_key,omitempty"`
}

type CustomProvider struct {
	ProviderID      string  `json:"provider_id,omitempty"`
	JWK             string  `json:"jwk,omitempty"`
	PEM             string  `json:"pem,omitempty"`
	CookieFieldName *string `json:"cookie_field_name,omitempty"`
	Audience        *string `json:"audience,omitempty"`
	Issuer          *string `json:"issuer,omitempty"`
	KeyType         KeyType `json:"key_type,omitempty"`
}

type KeyType string

const (
	KeyTypeRSA     KeyType = "rsa"
	KeyTypeECDSA   KeyType = "ecdsa"
	KeyTypeEd25519 KeyType = "ed25519"
)

type AddProvidersResponse struct {
	Providers []*ProviderResponse `json:"providers"`
}

type ProviderResponse struct {
	ProviderID string `json:"provider_id"`
	Type       string `json:"type"`
}

type GetProvidersResponse struct {
	Providers []*ProviderResponse `json:"providers"`
}

type GetProviderResponse struct {
	ProviderID      string  `json:"provider_id"`
	Type            string  `json:"type"`
	PublishableKey  string  `json:"publishable_key,omitempty"`
	JWK             string  `json:"jwk,omitempty"`
	PEM             string  `json:"pem,omitempty"`
	CookieFieldName *string `json:"cookie_field_name,omitempty"`
	Audience        *string `json:"audience,omitempty"`
	Issuer          *string `json:"issuer,omitempty"`
	KeyType         KeyType `json:"key_type,omitempty"`
}

type UpdateProviderRequest struct {
	PublishableKey  string  `json:"publishable_key,omitempty"`
	JWK             string  `json:"jwk,omitempty"`
	PEM             string  `json:"pem,omitempty"`
	CookieFieldName *string `json:"cookie_field_name,omitempty"`
	Audience        *string `json:"audience,omitempty"`
	Issuer          *string `json:"issuer,omitempty"`
	KeyType         KeyType `json:"key_type,omitempty"`
}

type EncryptBodyRequest struct {
	EncryptionPart string `json:"encryption_part"`
}

type RegisterEncryptionKeyResponse struct {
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

type RotateEncryptionKeyPrepareRequest struct {
	EncryptionPart string `json:"encryption_part"`
}

type RotateEncryptionKeyPrepareResponse struct {
	EncryptionPart string `json:"encryption_part"`
}

type RotateEncryptionKeyCommitRequest struct {
	EncryptionPart    string `json:"encryption_part"`
	NewEncryptionPart string `json:"new_encryption_part"`
}

type RotateEncryptionKeyCommitResponse struct {
	Status RotationStatus `json:"status"`
}

type RotationStatus string

const (
	RotationCommitted        RotationStatus = "committed"
	RotationAlreadyCommitted RotationStatus = "already_committed"
	RotationCurrent          RotationStatus = "current"
)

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

// RotateAPISecretCommitResponse does not echo the secret: the caller sent it.
type RotateAPISecretCommitResponse struct {
	Status RotationStatus `json:"status"`
}
