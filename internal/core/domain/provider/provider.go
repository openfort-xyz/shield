package provider

type Provider struct {
	ID        string
	ProjectID string
	Type      Type
	Config    any // *CustomConfig or *OpenfortConfig
}

// Type is the provider type as callers and the database name it.
type Type string

const (
	TypeOpenfort Type = "OPENFORT"
	TypeCustom   Type = "CUSTOM"
)

type OpenfortConfig struct {
	ProviderID     string
	PublishableKey string
}

type CustomConfig struct {
	ProviderID      string
	JWK             string
	PEM             string
	CookieFieldName *string
	// Audience and Issuer, when set and non-empty, must match the token's
	// aud and iss claims.
	Audience *string
	Issuer   *string
	KeyType  KeyType
}

// KeyType is the type of a PEM public key, as callers name it. The database
// stores it in upper case.
type KeyType string

const (
	KeyTypeUnknown KeyType = ""
	KeyTypeRSA     KeyType = "rsa"
	KeyTypeECDSA   KeyType = "ecdsa"
	KeyTypeEd25519 KeyType = "ed25519"
)

func (k KeyType) IsValid() bool {
	return k == KeyTypeRSA || k == KeyTypeECDSA || k == KeyTypeEd25519
}
