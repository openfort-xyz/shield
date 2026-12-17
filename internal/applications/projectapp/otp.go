package projectapp

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/notifications"
	"github.com/openfort-xyz/shield/internal/core/domain/provider"
	"github.com/openfort-xyz/shield/internal/core/domain/usercontact"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/otp"
	"github.com/openfort-xyz/shield/pkg/validation"
)

const otpEmailSubject = "Openfort OTP"

// RequestTracker counts requests per key in the current clock hour.
type RequestTracker struct {
	clock  otp.Clock
	mu     sync.Mutex
	window time.Time
	counts map[string]int64
}

func NewRequestTracker(clock otp.Clock) *RequestTracker {
	return &RequestTracker{clock: clock}
}

// TrackRequest counts a request and reports whether key is within limit.
func (rt *RequestTracker) TrackRequest(key string, limit int64) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	if window := rt.clock.Now().Truncate(time.Hour); rt.counts == nil || !window.Equal(rt.window) {
		rt.window, rt.counts = window, make(map[string]int64)
	}
	if rt.counts[key] >= limit {
		return false
	}
	rt.counts[key]++
	return true
}

// otpUser names a user to the OTP service: external IDs are unique only
// within a provider.
func otpUser(providerID, userID string) string {
	return providerID + ":" + userID
}

// otpProviderID resolves the provider an OTP is for: the one named, or the
// project's only one.
func (a *ProjectApplication) otpProviderID(ctx context.Context, projectID, authProvider string) (string, error) {
	if authProvider == "" {
		providers, err := a.providerRepo.List(ctx, projectID)
		if err != nil {
			return "", err
		}
		if len(providers) != 1 {
			return "", domainErrors.ErrNoProviderSpecified
		}
		return providers[0].ID, nil
	}
	if authProvider != "custom" && authProvider != "openfort" {
		return "", domainErrors.ErrUnknownProviderType
	}
	prov, err := a.providerRepo.GetByProjectAndType(ctx, projectID, provider.Type(strings.ToUpper(authProvider)))
	if err != nil {
		return "", err
	}
	return prov.ID, nil
}

// GenerateOTP sends the user an OTP by email or phone. With skipVerification
// it records instead that the user signs up without one: such a session can
// create a share but not recover one, and as nothing is sent it is not rate
// limited.
func (a *ProjectApplication) GenerateOTP(ctx context.Context, userID string, skipVerification bool, email, phone *string, authProvider string) error {
	if a.notificationService == nil {
		return domainErrors.ErrMissingNotificationService
	}
	projectID := contexter.GetProjectID(ctx)
	proj, err := a.projectRepo.GetWithRateLimit(ctx, projectID)
	if err != nil {
		return err
	}
	if !proj.Enable2FA {
		return domainErrors.ErrProjectDoesntHave2FA
	}
	providerID, err := a.otpProviderID(ctx, projectID, authProvider)
	if err != nil {
		return err
	}
	if skipVerification {
		_, err := a.otpService.GenerateOTP(ctx, projectID, otpUser(providerID, userID), true)
		return err
	}

	var limit int64
	notif := &notifications.Notification{ProjectID: projectID, ExternalUserID: userID}
	switch {
	case email != nil:
		if !validation.IsValidEmail(*email) {
			return domainErrors.ErrEmailIsInvalid
		}
		notif.NotifType, limit = notifications.EmailNotificationType, proj.EmailRateLimit
	case phone != nil:
		if !validation.IsValidPhoneNumber(*phone) {
			return domainErrors.ErrPhoneNumberIsInvalid
		}
		notif.NotifType, limit = notifications.SMSNotificationType, proj.SMSRateLimit
	default:
		return domainErrors.ErrNoUserContactInformationProvided
	}
	// Each channel has its own limit, so each has its own count.
	if !a.rateLimiter.TrackRequest(projectID+":"+notif.NotifType, limit) {
		return domainErrors.ErrOTPRateLimitExceeded
	}

	// Before an OTP exists, so a contact other than the bound one never
	// receives or replaces one.
	bound, err := a.bindContact(ctx, projectID, userID, email, phone)
	if err != nil {
		return err
	}
	if notif.Price, err = a.sendOTP(ctx, projectID, otpUser(providerID, userID), userID, email, phone); err != nil {
		// The contact got no OTP, so it has not earned the binding, and
		// keeping it would lock the user out of correcting a mistyped one.
		if bound {
			err = errors.Join(err, a.userContactRepo.DeleteByUserID(ctx, projectID, userID))
		}
		return err
	}
	return a.notificationsRepo.Save(ctx, notif)
}

// bindContact checks the contact against the one bound to the user in the
// project, binding it when there is none. It reports whether it bound it.
func (a *ProjectApplication) bindContact(ctx context.Context, projectID, userID string, email, phone *string) (bool, error) {
	want := usercontact.UserContact{ProjectID: projectID, ExternalUserID: userID}
	if email != nil {
		want.Email = hashContact(*email)
	} else {
		want.Phone = hashContact(*phone)
	}

	got, err := a.userContactRepo.GetByUserID(ctx, projectID, userID)
	if errors.Is(err, domainErrors.ErrUserContactNotFound) {
		err := a.userContactRepo.Save(ctx, &want)
		return err == nil, err
	}
	if err != nil {
		return false, err
	}
	if (email != nil && got.Email != want.Email) || (email == nil && got.Phone != want.Phone) {
		return false, domainErrors.ErrUserContactInformationMismatch
	}
	return false, nil
}

func hashContact(contact string) string {
	sum := sha512.Sum512([]byte(contact))
	return hex.EncodeToString(sum[:])
}

// sendOTP issues an OTP and delivers it to the contact, returning the price.
// An OTP whose delivery failed is discarded, so a failed request leaves none
// pending.
func (a *ProjectApplication) sendOTP(ctx context.Context, projectID, otpUserID, userID string, email, phone *string) (price float32, err error) {
	code, err := a.otpService.GenerateOTP(ctx, projectID, otpUserID, false)
	if err != nil {
		return 0, err
	}
	if email != nil {
		price, err = a.notificationService.SendEmail(ctx, *email, otpEmailSubject, code, userID)
	} else {
		price, err = a.notificationService.SendSMS(ctx, *phone, code)
	}
	if err != nil {
		return 0, errors.Join(err, a.otpService.DeleteOTP(ctx, projectID, otpUserID))
	}
	return price, nil
}
