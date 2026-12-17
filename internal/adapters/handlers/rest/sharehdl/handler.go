package sharehdl

import (
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	ua "github.com/mileusna/useragent"
	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest/api"
	"github.com/openfort-xyz/shield/internal/applications/shareapp"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
)

const (
	EncryptionPartHeader    = "X-Encryption-Part"
	EncryptionSessionHeader = "X-Encryption-Session"
	// maxBulkSize caps the keys of one bulk encryption lookup.
	maxBulkSize = 100
)

// Handler serves the share routes. Each method is adapted by api.Handle.
type Handler struct {
	app *shareapp.ShareApplication
}

func New(app *shareapp.ShareApplication) *Handler {
	return &Handler{app: app}
}

// headerOptions reads the caller's half of the key for a share read.
func headerOptions(r *http.Request) []shareapp.Option {
	return []shareapp.Option{
		shareapp.WithEncryptionPart(r.Header.Get(EncryptionPartHeader)),
		shareapp.WithEncryptionSession(r.Header.Get(EncryptionSessionHeader)),
	}
}

func (h *Handler) Keychain(r *http.Request) (any, error) {
	shares, err := h.app.GetKeychainShares(r.Context(), orNil(r.URL.Query().Get("reference")), headerOptions(r)...)
	if err != nil {
		return nil, err
	}
	var resp KeychainResponse
	for _, shr := range shares {
		resp.Shares = append(resp.Shares, fromDomain(shr))
	}
	return resp, nil
}

func (h *Handler) GetShare(r *http.Request) (any, error) {
	shr, err := h.app.GetShare(r.Context(), headerOptions(r)...)
	if err != nil {
		return nil, err
	}
	return fromDomain(shr), nil
}

func (h *Handler) GetShareByReference(r *http.Request) (any, error) {
	shr, err := h.app.GetShareByReference(r.Context(), mux.Vars(r)["reference"], headerOptions(r)...)
	if err != nil {
		return nil, err
	}
	return fromDomain(shr), nil
}

func (h *Handler) RegisterShare(r *http.Request) (any, error) {
	return h.registerShare(r)
}

// PreRegisterShare serves the API-secret-authenticated /admin/preregister route.
func (h *Handler) PreRegisterShare(r *http.Request) (any, error) {
	return h.registerShare(r, shareapp.AsPreregistration())
}

func (h *Handler) registerShare(r *http.Request, opts ...shareapp.Option) (any, error) {
	req, err := decodeShare(r)
	if err != nil {
		return nil, err
	}
	opts = append(opts, shareapp.WithEncryptionPart(req.EncryptionPart), shareapp.WithEncryptionSession(req.EncryptionSession))
	return nil, h.app.RegisterShare(r.Context(), req.toDomain(), opts...)
}

func (h *Handler) UpdateShare(r *http.Request) (any, error) {
	req, err := decodeShare(r)
	if err != nil {
		return nil, err
	}
	shr, err := h.app.UpdateShare(r.Context(), req.toDomain(), req.Reference,
		shareapp.WithEncryptionPart(req.EncryptionPart),
		shareapp.WithEncryptionSession(req.EncryptionSession),
		shareapp.WithRecoveryChangeSession(r.Header.Get(EncryptionSessionHeader)))
	if err != nil {
		return nil, err
	}
	return fromDomain(shr), nil
}

// DeleteShare deletes the share with the path's reference, or the user's
// default share.
func (h *Handler) DeleteShare(r *http.Request) (any, error) {
	return nil, h.app.DeleteShare(r.Context(), orNil(mux.Vars(r)["reference"]),
		shareapp.WithRecoveryChangeSession(r.Header.Get(EncryptionSessionHeader)))
}

// decodeShare reads and validates a share, describing a passkey's device from
// the User-Agent when the caller does not.
func decodeShare(r *http.Request) (*Share, error) {
	req, err := api.Decode[Share](r)
	if err != nil {
		return nil, err
	}
	if err := validateShare(req); err != nil {
		return nil, err
	}
	if req.PasskeyReference != nil && req.PasskeyReference.PasskeyEnv == nil {
		req.PasskeyReference.PasskeyEnv, err = parseUserAgent(r)
	}
	return req, err
}

func parseUserAgent(r *http.Request) (*share.PasskeyEnv, error) {
	headers := r.Header["User-Agent"]
	if len(headers) > 1 {
		return nil, api.ErrBadRequestWithMessage("header User-Agent needs to be defined exactly once")
	}
	if len(headers) == 0 {
		return &share.PasskeyEnv{}, nil // stored as unknown
	}
	agent := ua.Parse(headers[0])
	if agent.Device == "" {
		switch {
		case agent.Mobile:
			agent.Device = "Mobile"
		case agent.Desktop:
			agent.Device = "Desktop"
		case agent.Tablet:
			agent.Device = "Tablet"
		default:
			agent.Device = "unknown"
		}
	}
	return &share.PasskeyEnv{Name: &agent.Name, OS: &agent.OS, OSVersion: &agent.OSVersion, Device: &agent.Device}, nil
}

// GetShareEncryption returns how the user's share is encrypted, with the key
// derivation parameters for user entropy.
func (h *Handler) GetShareEncryption(r *http.Request) (any, error) {
	entropy, params, err := h.app.GetShareEncryption(r.Context())
	if err != nil {
		return nil, err
	}
	resp := GetShareEncryptionResponse{Entropy: entropy}
	if entropy == share.EntropyUser && params != nil {
		resp.Salt, resp.Iterations, resp.Length, resp.Digest = &params.Salt, &params.Iterations, &params.Length, &params.Digest
	}
	return resp, nil
}

// GetSharesEncryptionForReferences maps each requested reference to how its
// share in the project is encrypted.
func (h *Handler) GetSharesEncryptionForReferences(r *http.Request) (any, error) {
	req, err := api.Decode[GetSharesEncryptionForReferencesRequest](r)
	if err != nil {
		return nil, err
	}
	if err := checkBulkSize(req.References); err != nil {
		return nil, err
	}
	found, err := h.app.GetSharesEncryptionForReferences(r.Context(), req.References)
	if err != nil {
		return nil, err
	}
	return toEncryptionTypes(req.References, found), nil
}

// GetSharesEncryptionForUsers maps each requested external user ID to how the
// user's oldest share (with the given reference, if any) is encrypted.
func (h *Handler) GetSharesEncryptionForUsers(r *http.Request) (any, error) {
	req, err := api.Decode[GetSharesEncryptionForUsersRequest](r)
	if err != nil {
		return nil, err
	}
	if err := checkBulkSize(req.UserIDs); err != nil {
		return nil, err
	}
	found, err := h.app.GetSharesEncryptionForUsers(r.Context(), req.UserIDs, req.Reference)
	if err != nil {
		return nil, err
	}
	return toEncryptionTypes(req.UserIDs, found), nil
}

func checkBulkSize(keys []string) error {
	if len(keys) > maxBulkSize {
		return api.ErrBadRequestWithMessage(fmt.Sprintf("Requests with more than %d elements are not allowed", maxBulkSize))
	}
	return nil
}

// ExportShare returns a share as stored, without decryption.
func (h *Handler) ExportShare(r *http.Request) (any, error) {
	shr, err := h.app.ExportShare(r.Context(), mux.Vars(r)["reference"])
	if err != nil {
		return nil, err
	}
	resp := ExportShareResponse{
		migratedShare: migratedShare{
			Secret:               shr.Secret,
			Entropy:              shr.Entropy,
			Reference:            orEmpty(shr.Reference),
			ShareStorageMethodID: shr.ShareStorageMethodID,
		},
		PasskeyReference: shr.PasskeyReference,
	}
	if shr.EncryptionParameters != nil {
		resp.EncryptionParameters = *shr.EncryptionParameters
	}
	return resp, nil
}

// ImportShare stores a previously exported share.
func (h *Handler) ImportShare(r *http.Request) (any, error) {
	req, err := api.Decode[ImportShareRequest](r)
	if err != nil {
		return nil, err
	}
	if err := validateImport(req); err != nil {
		return nil, err
	}
	shr := &share.Share{
		UserID:               req.UserID,
		Secret:               req.Secret,
		Entropy:              req.Entropy,
		ShareStorageMethodID: req.ShareStorageMethodID,
		Reference:            orNil(req.Reference),
		EncryptionParameters: req.OrNil(),
	}
	if req.Entropy == share.EntropyPasskey && req.PasskeyReference != nil {
		shr.PasskeyReference = &share.PasskeyReference{PasskeyID: uuid.NewString(), PasskeyEnv: req.PasskeyReference}
	}
	return nil, h.app.ImportShare(r.Context(), shr)
}

func (h *Handler) GetShareStorageMethods(r *http.Request) (any, error) {
	methods, err := h.app.GetShareStorageMethods(r.Context())
	if err != nil {
		return nil, err
	}
	return GetShareStorageMethodsResponse{Methods: methods}, nil
}
