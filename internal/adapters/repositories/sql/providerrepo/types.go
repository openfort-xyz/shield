package providerrepo

import (
	"time"

	"gorm.io/gorm"
)

type Provider struct {
	ID        string         `gorm:"column:id;primary_key"`
	ProjectID string         `gorm:"column:project_id;not null"`
	Type      Type           `gorm:"column:type;not null"`
	CreatedAt time.Time      `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time      `gorm:"column:updated_at;autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at"`

	Openfort *ProviderOpenfort
	Custom   *ProviderCustom
}

func (Provider) TableName() string {
	return "shld_providers"
}

type Type string

const (
	TypeOpenfort Type = "OPENFORT"
	TypeCustom   Type = "CUSTOM"
)

type ProviderOpenfort struct {
	ProviderID     string `gorm:"column:provider_id;primary_key"`
	PublishableKey string `gorm:"column:publishable_key"`
}

func (ProviderOpenfort) TableName() string {
	return "shld_openfort_providers"
}

type ProviderCustom struct {
	ProviderID      string   `gorm:"column:provider_id;primary_key"`
	JWKUrl          *string  `gorm:"column:jwk_url"`
	PEM             *string  `gorm:"column:pem_cert"`
	CookieFieldName *string  `gorm:"column:cookie_field_name"`
	Audience        *string  `gorm:"column:audience"`
	Issuer          *string  `gorm:"column:issuer"`
	KeyType         *KeyType `gorm:"column:key_type"`
}

func (ProviderCustom) TableName() string {
	return "shld_custom_providers"
}

type KeyType string

const (
	KeyTypeRSA KeyType = "RSA"
	KeyTypeEC  KeyType = "ECDSA"
	KeyTypeEd  KeyType = "ED25519"
)
