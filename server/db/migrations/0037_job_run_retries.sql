-- 0037: a failed run of a job that must succeed is tried again.
--
-- The search catalog and the IMDb ratings are built by worker jobs that run
-- at start-up when what they make is missing, then on their schedule. A
-- first start that could not reach TMDB or IMDb used to record the run as
-- failed and leave it there: the catalog stayed empty until Sunday while
-- the site looked healthy. Such a job is now tried again with a growing
-- wait (internal/jobs, Job.Retry) under the same (job, due_at) row, so a
-- retry is claimed exactly as the first try was and still runs only once.
--
-- attempts: how many times this due run has been started.
-- retry_at: when a failed run is tried next, by its retry or by the next
-- scheduled run; NULL for a job that is never retried and once a run has
-- worked. The admins' notices read it ("tried again at ...").
-- Both are additive: an older worker ignores them.
ALTER TABLE job_runs
    ADD COLUMN attempts integer NOT NULL DEFAULT 1,
    ADD COLUMN retry_at timestamp with time zone;
