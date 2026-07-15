// Package secrets: docker-secrets → env resolver (Phase G13.9.4).
//
// Docker compose's `secrets:` mounts each secret at
// /run/secrets/<name> (text file). The standard pattern for tools
// that don't natively read these files (Go binaries are a
// notable example) is the "_FILE" convention:
//
//   - the orchestrator sets <VAR>_FILE=/run/secrets/<name>
//   - the application reads the file contents into <VAR>
//
// This is the same pattern as PostgreSQL's
// `POSTGRES_PASSWORD_FILE`, MySQL 8's `MYSQL_ROOT_PASSWORD_FILE`,
// and the Twelve-Factor App's "secrets in env" reading.
//
// ResolveAll walks the process env once at startup, looks for any
// "<X>_FILE" entry whose "<X>" counterpart is unset, and reads
// the file contents into "<X>". Idempotent and side-effect-free
// beyond setting the resolved env var.
//
// Failure mode: a missing / unreadable _FILE is logged and the
// corresponding <X> is left unset. We deliberately do NOT panic
// — secrets may be optional (e.g. REDIS_PASSWORD when Redis is
// un-authenticated) and the caller should observe the resulting
// env behavior (e.g. "dial tcp: connection refused" with
// "auth required") rather than crashing the whole process.
package secrets

import (
	"fmt"
	"os"
	"strings"

	"go.uber.org/zap"
)

// suffix is appended to env var names to find the file path.
// Standard convention; do not change without also updating the
// docker-compose secrets wiring.
const suffix = "_FILE"

// ResolveAll reads every "<X>_FILE" env var that has a real file
// path, and sets "<X>" to the file's contents. Runs once at
// startup (initialize/config.go calls it). Idempotent.
//
// log is the zap logger; if nil, warnings go to fmt.Fprintln(os.Stderr).
func ResolveAll(log *zap.Logger) {
	for _, kv := range os.Environ() {
		eq := strings.IndexByte(kv, '=')
		if eq < 0 {
			continue
		}
		key, val := kv[:eq], kv[eq+1:]
		if !strings.HasSuffix(key, suffix) {
			continue
		}
		// <X>_FILE → <X>
		envKey := strings.TrimSuffix(key, suffix)
		// Idempotency: if <X> is already set (e.g. by .env or
		// docker compose environment:), don't overwrite.
		if _, present := os.LookupEnv(envKey); present {
			continue
		}
		if val == "" {
			continue
		}
		data, err := os.ReadFile(val)
		if err != nil {
			warn(log, "secrets: read %s=%s failed: %v", envKey, val, err)
			continue
		}
		// Trim trailing newline (docker secret files have one).
		contents := strings.TrimRight(string(data), "\r\n")
		_ = os.Setenv(envKey, contents)
		if log != nil {
			log.Debug("secrets: loaded",
				zap.String("env", envKey),
				zap.String("file", val),
				zap.Int("bytes", len(contents)),
			)
		}
	}
}

// warn is a small helper to keep the no-log path off the critical
// path. We don't use log.Warn on the nil branch because that would
// require building a temporary logger just for one line.
func warn(log *zap.Logger, format string, args ...interface{}) {
	if log == nil {
		_, _ = fmt.Fprintf(os.Stderr, format+"\n", args...)
		return
	}
	log.Warn(fmt.Sprintf(format, args...))
}
