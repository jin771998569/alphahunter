-- scripts/db/cleanup-zombie-joblog-2026-07-20.sql
--
-- Purpose: mark job_log rows that are stuck in status='running' as
-- 'failed' so the scheduler monitoring view is no longer polluted by
-- records from a previous server process that was killed without
-- graceful shutdown.
--
-- Background
-- ----------
-- During a normal scheduler tick RunWithLogging flips the row from
-- 'running' to 'success' or 'failed' inside a single goroutine.
-- A SIGKILL (kill -9) or unhandled panic during a job bypasses that
-- transition, leaving the row in 'running' forever.
--
-- As of 2026-07-20 14:38 (Asia/Shanghai) the alphahunter DB has 3 such
-- rows: id 2477, 2490 (financial_sync) and 2495 (kline_sync) — all
-- started 2026-07-19 between 15:06 and 16:30 and never updated.
-- The server was restarted shortly after, so they will never finish.
--
-- Effect
-- ------
-- All running rows transition to failed, with finished_at defaulted
-- to started_at + 10 minutes (upper bound for a single tick). The
-- original error_message is preserved and a [cleanup] footer is
-- appended explaining the human action. records_affected is forced
-- to 0 (the row never reported a count because the goroutine died).
--
-- Reversibility
-- -------------
-- NOT REVERSIBLE in the sense of recovering the original goroutine
-- state, but the operation is auditable: the pre-update view is in
-- docs/ops/joblog-zombie-cleanup-2026-07-20.md and the appended
-- [cleanup] line preserves provenance.
--
-- Re-runnability
-- --------------
-- Idempotent. Re-running on an already-cleaned DB matches 0 rows.
--
-- Pre-flight (run first to confirm scope)
-- ---------------------------------------
--   SELECT id, job_name, started_at, finished_at
--   FROM job_log
--   WHERE status='running'
--   ORDER BY id;

UPDATE job_log
SET status         = 'failed',
    finished_at    = COALESCE(finished_at, DATE_ADD(started_at, INTERVAL 10 MINUTE)),
    records_affected = 0,
    error_message  = CONCAT(
        COALESCE(error_message, ''),
        CASE WHEN error_message IS NULL OR error_message = '' THEN '' ELSE '\n' END,
        '[cleanup 2026-07-20] marked failed by manual maintenance; original record stuck in running after server restart (see g15-data-sync-meta / Block 1.1)'
    )
WHERE status = 'running';
