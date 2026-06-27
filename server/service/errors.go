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
)

// Sentinel errors returned by MarketService methods. Handlers should
// use errors.Is to map them to HTTP status codes.
//
//   ErrNotFound     — entity (stock / kline / quote) requested by id
//                     does not exist (e.g. wrong ts_code or empty result).
//   ErrBadRequest   — caller passed malformed arguments (bad ts_code
//                     format, unsupported period, out-of-range limit).
//   ErrSourceError  — every data source in the chain failed; the
//                     problem is upstream, not the request.
//
// Anything else is a bug (panic / 500).
var (
	ErrNotFound    = errors.New("service: not found")
	ErrBadRequest  = errors.New("service: bad request")
	ErrSourceError = errors.New("service: source error")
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
