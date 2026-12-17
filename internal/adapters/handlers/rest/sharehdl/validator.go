package sharehdl

import (
	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest/api"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
)

func validateUserEntropyParams(p share.EncryptionParameters) error {
	if p.Salt == "" {
		return api.ErrBadRequestWithMessage("salt is required when entropy is user")
	}
	if p.Iterations <= 0 {
		return api.ErrBadRequestWithMessage("iterations must be positive when entropy is user")
	}

	inBits := p.Length >= 128 && p.Length <= 512 && p.Length%8 == 0
	switch p.Digest {
	case "argon2":
		if p.Length != 32 {
			return api.ErrBadRequestWithMessage("argon2 key length must be 32 bytes")
		}
	case "sha256", "sha512":
		// The lowercase legacy SHA digests report their key length in bits.
		if !inBits {
			return api.ErrBadRequestWithMessage("SHA key length must be between 128 and 512 bits in multiples of 8")
		}
	case "SHA-256", "SHA-512":
		// WebCrypto clients also use these digest names with lengths in bits.
		if inBytes := p.Length >= 16 && p.Length <= 64; !inBytes && !inBits {
			return api.ErrBadRequestWithMessage("SHA key length must be 16–64 bytes or 128–512 bits in multiples of 8")
		}
	default:
		return api.ErrBadRequestWithMessage("unsupported digest for user entropy")
	}
	return nil
}

func validateShare(s *Share) error {
	if s.Secret == "" {
		return api.ErrBadRequestWithMessage("secret is required")
	}
	if !s.ShareStorageMethodID.IsValid() {
		return api.ErrBadRequestWithMessage("invalid storage method")
	}

	hasUserEntropyParams := s.OrNil() != nil
	switch s.Entropy {
	case "", share.EntropyNone:
		return api.ErrBadRequestWithMessage("require share entropy to be set")
	case share.EntropyUser:
		return validateUserEntropyParams(s.EncryptionParameters)
	case share.EntropyProject:
		switch {
		case s.ShareStorageMethodID != share.StorageMethodShield:
			return api.ErrBadRequestWithMessage("storage_method must be Shield if entropy is project")
		case hasUserEntropyParams:
			return api.ErrBadRequestWithMessage("if user entropy is not set, encryption parameters should not be set")
		case s.EncryptionPart == "" && s.EncryptionSession == "":
			return api.ErrBadRequestWithMessage("encryption_part or encryption_session is required when entropy is project")
		}
	case share.EntropyPasskey:
		switch {
		case s.ShareStorageMethodID != share.StorageMethodShield:
			return api.ErrBadRequestWithMessage("storage_method must be Shield if entropy is passkey")
		case s.Reference == "" || s.Reference == share.DefaultReference:
			return api.ErrBadRequestWithMessage("share needs a valid share reference if entropy is passkey")
		case s.PasskeyReference == nil:
			return api.ErrBadRequestWithMessage("passkey_reference must be set if entropy is passkey")
		case s.PasskeyReference.PasskeyID == "":
			return api.ErrBadRequestWithMessage("passkey_reference must contain passkey_id if entropy is passkey")
		case hasUserEntropyParams:
			return api.ErrBadRequestWithMessage("if user entropy is not set, encryption parameters should not be set")
		case s.EncryptionPart != "" || s.EncryptionSession != "":
			// Those belong to project entropy; Shield only stores what the
			// passkey encrypted and which passkey that was.
			return api.ErrBadRequestWithMessage("encryption parameters should not be set for passkey entropy")
		}
	default:
		return api.ErrBadRequestWithMessage("invalid entropy")
	}
	return nil
}

func validateImport(req *ImportShareRequest) error {
	if req.Secret == "" {
		return api.ErrBadRequestWithMessage("secret is required")
	}
	if !req.ShareStorageMethodID.IsValid() {
		return api.ErrBadRequestWithMessage("invalid storage method")
	}
	switch req.Entropy {
	case share.EntropyUser:
		return validateUserEntropyParams(req.EncryptionParameters)
	case "", share.EntropyNone, share.EntropyProject, share.EntropyPasskey:
		return nil // project entropy has its own refusal in the application
	default:
		return api.ErrBadRequestWithMessage("invalid entropy")
	}
}
