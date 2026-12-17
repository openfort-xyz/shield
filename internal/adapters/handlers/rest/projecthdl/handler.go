package projecthdl

import (
	"context"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/gorilla/mux"
	"github.com/openfort-xyz/shield/internal/adapters/handlers/rest/api"
	"github.com/openfort-xyz/shield/internal/applications/projectapp"
)

// DeleteProjectTimeout bounds the project hard delete. It is kept under the
// Openfort API's 5 min purge call timeout so shield finishes first.
const DeleteProjectTimeout = 4 * time.Minute

// Handler serves the project routes. Each method is adapted by api.Handle.
type Handler struct {
	app *projectapp.ProjectApplication
}

func New(app *projectapp.ProjectApplication) *Handler {
	return &Handler{app: app}
}

func (h *Handler) CreateProject(r *http.Request) (any, error) {
	req, err := api.Decode[CreateProjectRequest](r)
	if err != nil {
		return nil, err
	}
	proj, err := h.app.CreateProject(r.Context(), req.Name, req.Enable2FA, req.GenerateEncryptionKey)
	if err != nil {
		return nil, err
	}
	return CreateProjectResponse{
		ID:             proj.ID,
		Name:           proj.Name,
		APIKey:         proj.APIKey,
		APISecret:      proj.APISecret,
		EncryptionPart: proj.EncryptionPart,
		Enabled2FA:     proj.Enable2FA,
	}, nil
}

func (h *Handler) GetProject(r *http.Request) (any, error) {
	proj, err := h.app.GetProject(r.Context())
	if err != nil {
		return nil, err
	}
	return GetProjectResponse{ID: proj.ID, Name: proj.Name, Enabled2FA: proj.Enable2FA}, nil
}

// DeleteProject permanently deletes the authenticated project and all its data.
func (h *Handler) DeleteProject(r *http.Request) (any, error) {
	// Detached from the client connection: a caller that gives up must not
	// roll back a half-done cascade, or every retry would start over. The
	// delete commits or rolls back on its own and a retry then finds the
	// project gone.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), DeleteProjectTimeout)
	defer cancel()
	return nil, h.app.DeleteProject(ctx)
}

// DisableProject blocks a project on every project-authenticated route
// except DELETE /project. Idempotent: the first disabled_at is kept.
func (h *Handler) DisableProject(r *http.Request) (any, error) {
	return nil, h.setProjectDisabled(r, true)
}

// EnableProject lifts a project's disable. Idempotent.
func (h *Handler) EnableProject(r *http.Request) (any, error) {
	return nil, h.setProjectDisabled(r, false)
}

func (h *Handler) setProjectDisabled(r *http.Request, disabled bool) error {
	req, err := api.Decode[SetProjectDisabledRequest](r)
	if err != nil {
		return err
	}
	if req.APIKey == "" {
		return api.ErrBadRequestWithMessage("api_key is required")
	}
	return h.app.SetProjectDisabled(r.Context(), req.APIKey, disabled)
}

func (h *Handler) AddProviders(r *http.Request) (any, error) {
	req, err := api.Decode[AddProvidersRequest](r)
	if err != nil {
		return nil, err
	}
	var cfg projectapp.ProviderConfig
	if custom := req.Providers.Custom; custom != nil {
		if cfg, err = custom.config(); err != nil {
			return nil, err
		}
	}
	if req.Providers.Openfort != nil {
		cfg.PublishableKey = req.Providers.Openfort.PublishableKey
	}
	providers, err := h.app.AddProviders(r.Context(), cfg)
	if err != nil {
		return nil, err
	}
	return toProvidersResponse(providers), nil
}

func (h *Handler) GetProviders(r *http.Request) (any, error) {
	providers, err := h.app.GetProviders(r.Context())
	if err != nil {
		return nil, err
	}
	return toProvidersResponse(providers), nil
}

func (h *Handler) GetProvider(r *http.Request) (any, error) {
	prov, err := h.app.GetProviderDetail(r.Context(), mux.Vars(r)["provider"])
	if err != nil {
		return nil, err
	}
	return toProviderResponse(prov), nil
}

func (h *Handler) UpdateProvider(r *http.Request) (any, error) {
	req, err := api.Decode[UpdateProviderRequest](r)
	if err != nil {
		return nil, err
	}
	cfg, err := req.config()
	if err != nil {
		return nil, err
	}
	cfg.PublishableKey = req.PublishableKey
	return nil, h.app.UpdateProvider(r.Context(), mux.Vars(r)["provider"], cfg)
}

func (h *Handler) DeleteProvider(r *http.Request) (any, error) {
	return nil, h.app.RemoveProvider(r.Context(), mux.Vars(r)["provider"])
}

func (h *Handler) RequestOTP(r *http.Request) (any, error) {
	req, err := api.Decode[GenerateOTPRequest](r)
	if err != nil {
		return nil, err
	}
	if !req.ParametersValid() {
		return nil, api.ErrBadRequestWithMessage("invalid parameters were passed")
	}
	return nil, h.app.GenerateOTP(r.Context(), req.UserID, req.DangerouslySkipVerification, req.Email, req.Phone, req.AuthProvider)
}

// EncryptProjectShares encrypts the project's plaintext shares.
func (h *Handler) EncryptProjectShares(r *http.Request) (any, error) {
	req, err := api.Decode[EncryptionPartBody](r)
	if err != nil {
		return nil, err
	}
	return nil, h.app.EncryptProjectShares(r.Context(), req.EncryptionPart)
}

// RegisterEncryptionSession stores the project's half of the key for one use.
func (h *Handler) RegisterEncryptionSession(r *http.Request) (any, error) {
	req, err := api.Decode[RegisterEncryptionSessionRequest](r)
	if err != nil {
		return nil, err
	}
	sessionID, err := h.app.RegisterEncryptionSession(r.Context(), req.EncryptionPart, req.UserID, req.OTPCode, req.AuthProvider)
	if err != nil {
		return nil, err
	}
	return RegisterEncryptionSessionResponse{SessionID: sessionID}, nil
}

func (h *Handler) RegisterEncryptionKey(r *http.Request) (any, error) {
	part, err := h.app.RegisterEncryptionKey(r.Context())
	if err != nil {
		return nil, err
	}
	return EncryptionPartBody{EncryptionPart: part}, nil
}

// Enable2FA enables two-factor authentication. It cannot be disabled again.
func (h *Handler) Enable2FA(r *http.Request) (any, error) {
	return nil, h.app.Enable2FA(r.Context())
}

// PrepareEncryptionKeyRotation verifies the current part and returns the
// project's half of a replacement key. Nothing changes until commit;
// preparing again replaces the pending key.
func (h *Handler) PrepareEncryptionKeyRotation(r *http.Request) (any, error) {
	req, err := api.Decode[EncryptionPartBody](r)
	if err != nil {
		return nil, err
	}
	if req.EncryptionPart == "" {
		return nil, api.ErrBadRequestWithMessage("encryption_part is required")
	}
	newPart, err := h.app.PrepareEncryptionKeyRotation(r.Context(), req.EncryptionPart)
	if err != nil {
		return nil, err
	}
	return EncryptionPartBody{EncryptionPart: newPart}, nil
}

// CommitEncryptionKeyRotation re-encrypts the project's shares under the
// prepared key. A retry after a successful commit answers already_committed.
func (h *Handler) CommitEncryptionKeyRotation(r *http.Request) (any, error) {
	req, err := api.Decode[RotateEncryptionKeyCommitRequest](r)
	if err != nil {
		return nil, err
	}
	if req.EncryptionPart == "" || req.NewEncryptionPart == "" {
		return nil, api.ErrBadRequestWithMessage("encryption_part and new_encryption_part are required")
	}
	committed, err := h.app.CommitEncryptionKeyRotation(r.Context(), req.EncryptionPart, req.NewEncryptionPart)
	if err != nil {
		return nil, err
	}
	return RotationStatusResponse{Status: rotationStatus(committed, RotationAlreadyCommitted)}, nil
}

// PrepareAPIKeyRotation returns a pending API key. The current key keeps
// working until the rotation is committed with the pending one.
func (h *Handler) PrepareAPIKeyRotation(r *http.Request) (any, error) {
	apiKey, err := h.app.PrepareAPIKeyRotation(r.Context())
	if err != nil {
		return nil, err
	}
	return RotateAPIKeyPrepareResponse{APIKey: apiKey}, nil
}

// CommitAPIKeyRotation, authenticated with the pending key, makes it current.
// A retry with the now-current key answers current.
func (h *Handler) CommitAPIKeyRotation(r *http.Request) (any, error) {
	apiKey, committed, err := h.app.CommitAPIKeyRotation(r.Context())
	if err != nil {
		return nil, err
	}
	return RotateAPIKeyCommitResponse{APIKey: apiKey, Status: rotationStatus(committed, RotationCurrent)}, nil
}

// PrepareAPISecretRotation returns a pending API secret. The current secret
// keeps working until the rotation is committed with the pending one.
func (h *Handler) PrepareAPISecretRotation(r *http.Request) (any, error) {
	secret, err := h.app.PrepareAPISecretRotation(r.Context())
	if err != nil {
		return nil, err
	}
	return RotateAPISecretPrepareResponse{APISecret: secret}, nil
}

// CommitAPISecretRotation, authenticated with the pending secret, makes it
// current. The response does not echo the secret: the caller sent it.
func (h *Handler) CommitAPISecretRotation(r *http.Request) (any, error) {
	committed, err := h.app.CommitAPISecretRotation(r.Context())
	if err != nil {
		return nil, err
	}
	return RotationStatusResponse{Status: rotationStatus(committed, RotationCurrent)}, nil
}

func rotationStatus(committed bool, otherwise RotationStatus) RotationStatus {
	if committed {
		return RotationCommitted
	}
	return otherwise
}

// tooLong reports whether s exceeds a column's width in characters.
func tooLong(s *string, width int) bool {
	return s != nil && utf8.RuneCountInString(*s) > width
}
