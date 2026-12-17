// Package notifications delivers OTPs by email (Resend) and SMS (SMSAPI).
package notifications

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/mail"
	"strings"
	"time"

	env "github.com/caarlos0/env/v10"
	"github.com/openfort-xyz/shield/internal/core/ports/services"
	"github.com/resend/resend-go/v3"
	"github.com/smsapi/smsapi-go/smsapi"
)

//go:embed otp_template.html
var otpTemplate string

type config struct {
	ResendAPIKey string `env:"RESEND_API_KEY"`
	FromEmail    string `env:"RESEND_FROM_EMAIL"`
	SenderName   string `env:"RESEND_EMAIL_SENDER_NAME"`
	SMSAPIKey    string `env:"SMS_API_KEY"`
}

type service struct {
	from  string
	email *resend.Client
	sms   *smsapi.Client
	html  *template.Template
}

// New returns the notification service the environment configures, or nil
// when either provider's API key is unset.
func New() (services.NotificationsService, error) {
	var cfg config
	if err := env.Parse(&cfg); err != nil {
		return nil, err
	}
	if cfg.ResendAPIKey == "" || cfg.SMSAPIKey == "" {
		return nil, nil
	}
	if cfg.FromEmail == "" || cfg.SenderName == "" {
		return nil, errors.New("RESEND_FROM_EMAIL and RESEND_EMAIL_SENDER_NAME are required with RESEND_API_KEY")
	}
	html, err := template.New("otp").Parse(otpTemplate)
	if err != nil {
		return nil, fmt.Errorf("failed to parse OTP template: %w", err)
	}
	return &service{
		from:  address(cfg.SenderName, cfg.FromEmail),
		email: resend.NewClient(cfg.ResendAPIKey),
		sms:   smsapi.NewInternationalClient(cfg.SMSAPIKey, &http.Client{Timeout: 30 * time.Second}),
		html:  html,
	}, nil
}

// address quotes name, so one holding a comma, quote or address cannot add
// to or replace the recipient.
func address(name, email string) string {
	return (&mail.Address{Name: name, Address: strings.TrimSpace(email)}).String()
}

// SendEmail sends otp to the address, with userID as its display name. It
// reports no price: email is billed by subscription.
func (s *service) SendEmail(ctx context.Context, to, subject, otp, userID string) (float32, error) {
	var html bytes.Buffer
	if err := s.html.Execute(&html, struct{ OTP string }{otp}); err != nil {
		return 0, fmt.Errorf("failed to execute template: %w", err)
	}
	_, err := s.email.Emails.SendWithContext(ctx, &resend.SendEmailRequest{
		From:    s.from,
		To:      []string{address(userID, to)},
		Subject: fmt.Sprintf("%s - %s", subject, time.Now().Format("Jan 02, 15:04")),
		Html:    html.String(),
		Text:    fmt.Sprintf("Your verification code is: %s\n\nThis code is valid for 5 minutes only. Do not share this code with anyone.", otp),
	})
	if err != nil {
		return 0, fmt.Errorf("failed to send email: %w", err)
	}
	return 0, nil
}

func (s *service) SendSMS(ctx context.Context, to, message string) (float32, error) {
	resp, err := s.sms.Sms.Send(ctx, to, message, "")
	if err != nil {
		return 0, fmt.Errorf("failed to send SMS: %w", err)
	}
	if len(resp.Collection) == 0 {
		return 0, errors.New("SMS provider accepted no message")
	}
	return resp.Collection[0].Points, nil
}
