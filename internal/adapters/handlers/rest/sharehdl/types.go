package sharehdl

import "github.com/openfort-xyz/shield/internal/core/domain/share"

// Share is the wire form of a share. A response leaves the encryption part
// and session empty.
type Share struct {
	Secret  string        `json:"secret"`
	Entropy share.Entropy `json:"entropy"`
	share.EncryptionParameters
	EncryptionPart       string                  `json:"encryption_part,omitempty"`
	EncryptionSession    string                  `json:"encryption_session,omitempty"`
	Reference            string                  `json:"reference,omitempty"`
	ShareStorageMethodID share.StorageMethodID   `json:"storage_method_id,omitempty"`
	PasskeyReference     *share.PasskeyReference `json:"passkey_reference,omitempty"`
	KeychainID           string                  `json:"keychain_id,omitempty"`
}

func (s *Share) toDomain() *share.Share {
	shr := &share.Share{
		Secret:               s.Secret,
		Entropy:              s.Entropy,
		ShareStorageMethodID: s.ShareStorageMethodID,
		EncryptionParameters: s.OrNil(),
		KeychainID:           orNil(s.KeychainID),
		Reference:            orNil(s.Reference),
	}
	switch {
	case shr.EncryptionParameters != nil:
		shr.Entropy = share.EntropyUser
	case s.EncryptionPart != "" || s.EncryptionSession != "":
		shr.Entropy = share.EntropyProject
	}
	if s.Entropy == share.EntropyPasskey {
		shr.PasskeyReference = s.PasskeyReference
	}
	return shr
}

func fromDomain(s *share.Share) *Share {
	shr := &Share{
		Secret:               s.Secret,
		Entropy:              s.Entropy,
		ShareStorageMethodID: s.ShareStorageMethodID,
		PasskeyReference:     s.PasskeyReference,
		KeychainID:           orEmpty(s.KeychainID),
		Reference:            orEmpty(s.Reference),
	}
	if s.EncryptionParameters != nil {
		shr.EncryptionParameters = *s.EncryptionParameters
	}
	return shr
}

func orNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// migratedShare is what an export and an import carry alike.
type migratedShare struct {
	Secret  string        `json:"secret"`
	Entropy share.Entropy `json:"entropy"`
	share.EncryptionParameters
	Reference            string                `json:"reference,omitempty"`
	ShareStorageMethodID share.StorageMethodID `json:"storage_method_id"`
}

type ExportShareResponse struct {
	migratedShare
	PasskeyReference *share.PasskeyReference `json:"passkey_reference,omitempty"`
}

type ImportShareRequest struct {
	migratedShare
	UserID           string            `json:"user_id"`
	PasskeyReference *share.PasskeyEnv `json:"passkey_reference,omitempty"`
}

type GetShareEncryptionResponse struct {
	Entropy    share.Entropy `json:"entropy"`
	Salt       *string       `json:"salt,omitempty"`
	Iterations *int          `json:"iterations,omitempty"`
	Length     *int          `json:"length,omitempty"`
	Digest     *string       `json:"digest,omitempty"`
}

type KeychainResponse struct {
	Shares []*Share `json:"shares"`
}

type GetShareStorageMethodsResponse struct {
	Methods []*share.StorageMethod `json:"methods"`
}

type GetSharesEncryptionForReferencesRequest struct {
	References []string `json:"references"`
}

type GetSharesEncryptionForUsersRequest struct {
	UserIDs   []string `json:"user_ids"`
	Reference *string  `json:"reference"`
}

type EncryptionTypeResponse struct {
	Status         string            `json:"status"` // "found" or "not-found"
	EncryptionType *share.Entropy    `json:"encryption_type,omitempty"`
	PasskeyID      *string           `json:"passkey_id,omitempty"`
	PasskeyEnv     *share.PasskeyEnv `json:"passkey_env,omitempty"`
}

type EncryptionTypesResponse struct {
	EncryptionTypes map[string]EncryptionTypeResponse `json:"encryption_types"`
}

// toEncryptionTypes answers every requested key, "not-found" for one that has
// no share in the project, so a caller learns nothing about other projects.
func toEncryptionTypes(requested []string, found map[string]share.RecoveryInfo) EncryptionTypesResponse {
	types := make(map[string]EncryptionTypeResponse, len(requested))
	for _, key := range requested {
		info, ok := found[key]
		if !ok {
			types[key] = EncryptionTypeResponse{Status: "not-found"}
			continue
		}
		types[key] = EncryptionTypeResponse{
			Status:         "found",
			EncryptionType: &info.Entropy,
			PasskeyID:      info.PasskeyID,
			PasskeyEnv:     share.ParsePasskeyEnv(info.PasskeyEnv),
		}
	}
	return EncryptionTypesResponse{EncryptionTypes: types}
}
