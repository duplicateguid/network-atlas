package model

import "errors"

// The errors the interfaces return, wrapped or not, so that callers can tell
// them apart with errors.Is.
var (
	ErrNotFound    = errors.New("not found")
	ErrInvalid     = errors.New("invalid value")
	ErrBusy        = errors.New("already running")
	ErrDisabled    = errors.New("AI enrichment is off")
	ErrDailyLimit  = errors.New("daily call limit reached")
	ErrNotEligible = errors.New("not a private, directly connected subnet")
)
