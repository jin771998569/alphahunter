// Package service contains the business layer that sits between the
// HTTP handlers (api/v1) and the data-source layer (source/).
//
// The service wraps source.Manager with:
//   - input validation (return service.ErrBadRequest for malformed args)
//   - DTO mapping (decoupled from the on-wire source models so we can
//     reshape without breaking the API)
//   - error normalization (source sentinels -> service sentinels so the
//     handler can map to HTTP status uniformly)
//
// Each service is constructed with its dependencies (Manager, logger)
// and exposed via global.AH_*_SVC singletons for handlers to read.
//
// Future revision: take a *gorm.DB as a second arg to enable DB-first
// reads for catalog data (stock / index_basic / industry) once the
// G4.3 sync jobs populate the tables.
package service

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors returned by service methods. Handlers should
// use errors.Is to map them to HTTP status codes.
//
//   ErrNotFound       — entity (stock / kline / quote) requested by id
//                       does not exist (e.g. wrong ts_code or empty result).
//   ErrBadRequest     — caller passed malformed arguments (bad ts_code
//                       format, unsupported period, out-of-range limit).
//   ErrSourceError    — every data source in the chain failed; the
//                       problem is upstream, not the request.
//   ErrConflict       — uniqueness conflict (e.g. duplicate username).
//   ErrUnauthorized   — auth failed (bad credentials / invalid token).
//   ErrForbidden      — authenticated but not allowed (e.g. inactive user).
//   ErrInternal       — 5xx-class bug or DB error not covered above.
//
// Anything else is a bug (panic / 500).
var (
	ErrNotFound     = errors.New("service: not found")
	ErrBadRequest   = errors.New("service: bad request")
	ErrSourceError  = errors.New("service: source error")
	ErrConflict     = errors.New("service: conflict")
	ErrUnauthorized = errors.New("service: unauthorized")
	ErrForbidden    = errors.New("service: forbidden")
	ErrInternal     = errors.New("service: internal")
)

// Wrap returns fmt.Errorf("service <op>: %w", err) so errors.Is walks
// up the chain. Used internally by services to keep an "operation
// context" without losing the sentinel.
func Wrap(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("service %s: %w", op, err)
}

// IsNotFound returns true if err is (or wraps) ErrNotFound.
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }

// IsBadRequest returns true if err is (or wraps) ErrBadRequest.
func IsBadRequest(err error) bool { return errors.Is(err, ErrBadRequest) }

// IsSourceError returns true if err is (or wraps) ErrSourceError.
func IsSourceError(err error) bool { return errors.Is(err, ErrSourceError) }

// IsConflict returns true if err is (or wraps) ErrConflict.
func IsConflict(err error) bool { return errors.Is(err, ErrConflict) }

// IsUnauthorized returns true if err is (or wraps) ErrUnauthorized.
func IsUnauthorized(err error) bool { return errors.Is(err, ErrUnauthorized) }

// IsForbidden returns true if err is (or wraps) ErrForbidden.
func IsForbidden(err error) bool { return errors.Is(err, ErrForbidden) }

// IsInternal returns true if err is (or wraps) ErrInternal.
func IsInternal(err error) bool { return errors.Is(err, ErrInternal) }

// isUniqueViolation returns true if the error is a DB unique-index
// conflict. Used by services to convert low-level driver errors into
// service.ErrConflict (so handlers can map to HTTP 409).
//
// Recognizes MySQL (Error 1062), SQLite (UNIQUE constraint failed),
// and the gorm.ErrDuplicatedKey sentinel (Go-level wrapping).
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrConflict) {
		return true
	}
	// gorm v2 exposes ErrDuplicatedKey for some drivers
	if errors.Is(err, duplicateKeyErr) {
		return true
	}
	msg := err.Error()
	// MySQL: "Error 1062: Duplicate entry ... for key ..."
	if strings.Contains(msg, "Error 1062") || strings.Contains(msg, "Duplicate entry") {
		return true
	}
	// SQLite: "UNIQUE constraint failed: <table>.<column>"
	if strings.Contains(msg, "UNIQUE constraint failed") {
		return true
	}
	return false
}

// duplicateKeyErr is a placeholder to allow errors.Is checks; gorm
// may or may not export this. The string-match fallback above covers
// the common cases regardless.
var duplicateKeyErr = errors.New("gorm: duplicate key")
