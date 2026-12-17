package otp

// Request is a pending OTP verification.
type Request struct {
	OTP              string `json:"otp"`
	CreatedAt        int64  `json:"created_at"` // Unix milliseconds
	FailedAttempts   int    `json:"failed_attempts"`
	SkipVerification bool   `json:"skip_verification"`
}
