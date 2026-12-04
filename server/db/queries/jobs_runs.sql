-- The worker's run records (migration 0018, retries 0037).

-- JobRunClaim takes one due run of a job. No row back: another worker (or an
-- earlier start of this one) already has it, and this one must not run it.
-- name: JobRunClaim :one
INSERT INTO job_runs (job, due_at, worker)
VALUES ($1, $2, $3)
ON CONFLICT (job, due_at) DO NOTHING
RETURNING attempts;

-- JobRunRetry takes a due run that finished with an error again, for one
-- more try. Only a finished, failed run can be taken, so two workers never
-- retry it at once: no row back means another has it (or it worked). The
-- last error and retry_at stay until this try finishes, so the admins'
-- notice stays up while it runs.
-- name: JobRunRetry :one
UPDATE job_runs
SET started_at = now(), finished_at = NULL, attempts = attempts + 1, worker = $3
WHERE job = $1 AND due_at = $2 AND finished_at IS NOT NULL AND error IS NOT NULL
RETURNING attempts;

-- name: JobRunFinish :exec
UPDATE job_runs SET finished_at = now(), error = $3, retry_at = $4 WHERE job = $1 AND due_at = $2;

-- JobRunLatest is the latest due run recorded for a job, finished or not;
-- no row when the job never ran under the Go worker.
-- name: JobRunLatest :one
SELECT due_at, finished_at, error FROM job_runs WHERE job = $1 ORDER BY due_at DESC LIMIT 1;

-- JobRunsRetrying is each job whose latest run failed and is tried again by
-- itself: what the admins' notices list. DISTINCT ON walks the primary key.
-- name: JobRunsRetrying :many
SELECT job, finished_at, error, attempts, retry_at FROM (
    SELECT DISTINCT ON (job) job, finished_at, error, attempts, retry_at
    FROM job_runs ORDER BY job, due_at DESC
) latest
WHERE error IS NOT NULL AND retry_at IS NOT NULL
ORDER BY job;

-- name: JobRunPrune :execrows
DELETE FROM job_runs WHERE started_at < $1;
