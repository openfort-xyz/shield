package sharerepo

import (
	"time"

	"github.com/openfort-xyz/shield/internal/core/domain/share"
	"gorm.io/gorm"
)

type Share struct {
	ID                   string                `gorm:"column:id;primary_key"`
	Data                 string                `gorm:"column:data; not null"`
	UserID               *string               `gorm:"column:user_id;default:null"`
	Entropy              share.Entropy         `gorm:"column:entropy;default:none"`
	Salt                 string                `gorm:"column:salt;default:null"`
	Iterations           int                   `gorm:"column:iterations;default:null"`
	Length               int                   `gorm:"column:length;default:null"`
	Digest               string                `gorm:"column:digest;default:null"`
	KeyChainID           *string               `gorm:"column:keychain_id;default:null"`
	Reference            *string               `gorm:"column:reference;default:null"`
	ShareStorageMethodID share.StorageMethodID `gorm:"column:storage_method_id;not null"`
	ShareStorageMethod   *ShareStorageMethod   `gorm:"foreignKey:ShareStorageMethodID"`
	PasskeyReference     *PasskeyReference     `gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE;foreignKey:ShareReference;references:ID"`
	CreatedAt            time.Time             `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt            time.Time             `gorm:"column:updated_at;autoUpdateTime"`
	DeletedAt            gorm.DeletedAt        `gorm:"column:deleted_at"`
}

func (Share) TableName() string {
	return "shld_shares"
}

type ShareStorageMethod struct {
	ID   int32  `gorm:"column:id;primary_key"`
	Name string `gorm:"column:name;not null"`
}

func (ShareStorageMethod) TableName() string {
	return "shld_share_storage_methods"
}

type PasskeyReference struct {
	PasskeyID      string  `gorm:"column:passkey_id;not null"`
	PasskeyEnv     *string `gorm:"column:passkey_env"`
	ShareReference string  `gorm:"column:share_reference;not null;primaryKey"`
	Share          Share   `gorm:"foreignKey:ShareReference;references:ID"`
}

func (PasskeyReference) TableName() string {
	return "shld_passkey_references"
}
