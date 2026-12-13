package provider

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

type KeyType int8

const (
	KeyTypeUnknown KeyType = iota
	KeyTypeRSA
	KeyTypeECDSA
	KeyTypeEd25519
)
