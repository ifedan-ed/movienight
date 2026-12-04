package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"movienight/server/internal/store"
)

// Job is one scheduled piece of work.
type Job struct {
	// Name is the job's id in job_runs and the log ("plays", "imdb", ...).
	Name     string
	Schedule Schedule
	// Run does the work. An error is recorded with the run and logged; the
	// next due time comes as usual, unless Retry says to try again sooner.
	Run func(ctx context.Context) error
	// Retry is for a job whose failed run leaves the install broken until
	// it works (the search catalog, the IMDb ratings): the waits between a
	// failed try and the next, the last one repeated (Backoff). Each try
	// re-takes the same job_runs row, so it still runs once however many
	// workers there are; tries stop once one works, or when the next
	// scheduled run would come first (that run takes over). A failure
	// still being tried again is shown to the admins (internal/status).
	// nil: never retried; the next due time is the next try.
	Retry []time.Duration

	// CatchUp says what happens at start-up when the latest due time
	// before now has no run recorded (the worker was down then, or this is
	// the first start under Go):
	//
	//   - within MaxLate of that due time, it is run now (claimed under the
	//     due time it stands in for, so it still runs only once);
	//   - otherwise, when Missing reports true (the IMDb ratings were never
	//     loaded, the catalog never built), it is run now too;
	//   - otherwise it waits for its next due time.
	//
	// When the latest due run was made, Missing is asked too: a run that
	// worked yet left nothing (see cmd/worker's catalog job) is made again.
	//
	// A job with Retry whose latest due run failed (or was cut short by a
	// shutdown) is tried again at once, its attempts carried on.
	//
	// MaxLate 0 and no Missing: never caught up (the digests, which keep
	// their own catch-up job, and interval jobs whose next run is near).
	MaxLate time.Duration
	Missing func(ctx context.Context) (bool, error)

	// Group: jobs of one group never run at the same time in this worker
	// (the digest kinds and their catch-up: run together, two would build
	// the same digest twice, a wasted model call). "" runs alone.
	Group string
}

// Backoff is the usual Retry: 1, 5, 15 and 60 minutes, then hourly. The
// first tries come soon (a network that was not up yet at start), the later
// ones seldom enough not to hammer a service that is down for a while.
var Backoff = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

// Runner runs the jobs of a worker that holds the schedule (see
// cmd/worker: one leader at a time). Every run is claimed in job_runs
// first, so even two runners at once (a leader change while the old one's
// run was still going) never run one due time twice.
type Runner struct {
	pool   *pgxpool.Pool
	q      *store.Queries
	log    *slog.Logger
	worker string
	now    func() time.Time

	mu     sync.Mutex
	groups map[string]*sync.Mutex
	wg     sync.WaitGroup
}

// NewRunner makes the runner.
func NewRunner(pool *pgxpool.Pool, log *slog.Logger) *Runner {
	host, _ := os.Hostname()
	return &Runner{pool: pool, q: store.New(pool), log: log, worker: fmt.Sprintf("%s/%d", host, os.Getpid()),
		now: time.Now, groups: map[string]*sync.Mutex{}}
}

func (r *Runner) group(name string) *sync.Mutex {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.groups[name] == nil {
		r.groups[name] = &sync.Mutex{}
	}
	return r.groups[name]
}

// Start runs every job on its schedule until ctx ends; Wait then returns
// once the runs under way have finished (their context is ctx too, so a
// shutdown cancels them and each stops at its next check).
func (r *Runner) Start(ctx context.Context, jobs []Job) {
	for _, j := range jobs {
		r.log.Info("job scheduled", "job", j.Name, "schedule", j.Schedule.String(),
			"next", j.Schedule.Next(r.now()).Format(time.RFC3339))
		r.wg.Add(1)
		go func(j Job) {
			defer r.wg.Done()
			r.loop(ctx, j)
		}(j)
	}
}

// Wait blocks until every job loop has stopped.
func (r *Runner) Wait() { r.wg.Wait() }

func (r *Runner) loop(ctx context.Context, j Job) {
	if due, again, ok := r.catchUpDue(ctx, j); ok {
		_, next := r.run(ctx, j, due, again)
		r.retry(ctx, j, due, next)
	}
	for {
		due := j.Schedule.Next(r.now())
		t := time.NewTimer(time.Until(due))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		// A run that took longer than the interval makes the next due time
		// come from now, so missed slots are skipped, not queued up
		// (APScheduler's coalesce).
		_, next := r.run(ctx, j, due, false)
		r.retry(ctx, j, due, next)
	}
}

// retry tries a failed run of due again at each time run hands back, until
// a try works, another worker has the run, retries are over (the next
// scheduled run comes first) or ctx ends.
func (r *Runner) retry(ctx context.Context, j Job, due time.Time, at *time.Time) {
	for at != nil {
		t := time.NewTimer(time.Until(*at))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		_, at = r.run(ctx, j, due, true)
	}
}

// nextTry is when a run that failed on its attempts-th try is tried again,
// or nil when the job is never retried. When the next scheduled run comes
// first, that is the next try: the chain of retries ends there (stop) and
// the scheduled run takes over, so retries never pile up on a schedule.
func (r *Runner) nextTry(j Job, attempts int32) (at *time.Time, stop bool) {
	if len(j.Retry) == 0 {
		return nil, true
	}
	i := min(int(attempts)-1, len(j.Retry)-1)
	now := r.now()
	t := now.Add(j.Retry[max(i, 0)])
	if j.Schedule != nil {
		if next := j.Schedule.Next(now); !t.Before(next) {
			return &next, true
		}
	}
	return &t, false
}

// catchUpDue decides the start-up catch-up (Job.CatchUp): the due time to
// run now, whether that is a retry of a failed run already recorded, and
// whether there is anything to run at all.
func (r *Runner) catchUpDue(ctx context.Context, j Job) (due time.Time, again, ok bool) {
	now := r.now()
	prev := j.Schedule.Prev(now)
	latest, err := r.q.JobRunLatest(ctx, j.Name)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		r.log.Error("job runs unreadable; no catch-up", "job", j.Name, "err", err)
		return time.Time{}, false, false
	}
	if err == nil && !latest.DueAt.Before(prev) {
		// The latest due run was made (or is being made). Tried again now
		// when it failed and the job is retried: a worker restarted while
		// it waited for its next try, or a shutdown cut the run short.
		if len(j.Retry) > 0 && latest.FinishedAt != nil && latest.Error != nil {
			r.log.Warn("job's last run failed; trying it again now", "job", j.Name,
				"due", latest.DueAt.Format(time.RFC3339), "err", *latest.Error)
			return latest.DueAt, true, true
		}
		// A run that worked but left what it makes missing (a catalog
		// build that read no title, from before such a build counted as a
		// failure) is made again now, under this moment's due time: the
		// due run's own row is taken. Only after a finished, clean run: one
		// still under way (another leader's) is never doubled.
		if latest.FinishedAt != nil && latest.Error == nil && j.Missing != nil && r.missing(ctx, j) {
			return now, false, true
		}
		return time.Time{}, false, false
	}
	if j.MaxLate > 0 && now.Sub(prev) <= j.MaxLate {
		r.log.Info("job catching up a run missed while no worker ran", "job", j.Name, "due", prev.Format(time.RFC3339))
		return prev, false, true
	}
	if j.Missing != nil && r.missing(ctx, j) {
		return prev, false, true
	}
	return time.Time{}, false, false
}

// missing asks the job's Missing at start-up; a check that fails counts as
// not missing (the job waits for its schedule) and is logged.
func (r *Runner) missing(ctx context.Context, j Job) bool {
	missing, err := j.Missing(ctx)
	if err != nil {
		r.log.Error("job's start-up check failed; waiting for its schedule", "job", j.Name, "err", err)
		return false
	}
	if missing {
		r.log.Info("job running now: what it makes is missing", "job", j.Name)
	}
	return missing
}

// RunOnce claims the job's run for due and makes it; false when another
// worker (or an earlier start) has it. Exported for the tests and for an
// admin "run now" (which passes the due time it stands for).
// It never waits to retry: a failed run of a job with Retry is left for
// the job's own loop (or the next start's catch-up) to try again.
func (r *Runner) RunOnce(ctx context.Context, j Job, due time.Time) bool {
	claimed, _ := r.run(ctx, j, due, false)
	return claimed
}

// run claims and makes one try of the job's run for due: the first try
// (a new job_runs row) or, when again, a retry of a failed one (the same
// row taken back). It reports whether it had the run and, for a failed try
// of a job with Retry whose next try comes before its next scheduled run,
// when to try again (nil otherwise).
func (r *Runner) run(ctx context.Context, j Job, due time.Time, again bool) (claimed bool, retryAt *time.Time) {
	if ctx.Err() != nil {
		return false, nil
	}
	if j.Group != "" {
		g := r.group(j.Group)
		g.Lock()
		defer g.Unlock()
	}
	var attempts int32
	var err error
	if again {
		attempts, err = r.q.JobRunRetry(ctx, store.JobRunRetryParams{Job: j.Name, DueAt: due, Worker: r.worker})
	} else {
		attempts, err = r.q.JobRunClaim(ctx, store.JobRunClaimParams{Job: j.Name, DueAt: due, Worker: r.worker})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		r.log.Info("job run already claimed elsewhere", "job", j.Name, "due", due.Format(time.RFC3339), "retry", again)
		return false, nil
	}
	if err != nil {
		r.log.Error("job run could not be claimed; skipped", "job", j.Name, "retry", again, "err", err)
		return false, nil
	}
	start := r.now()
	runErr := safeRun(ctx, j.Run)
	secs := int(r.now().Sub(start).Seconds())
	var msg *string
	var next *time.Time // retry_at: when this failed run is tried next
	switch {
	case runErr == nil:
		r.log.Info("job done", "job", j.Name, "attempt", attempts, "seconds", secs)
	case len(j.Retry) == 0:
		r.log.Error("job failed", "job", j.Name, "due", due.Format(time.RFC3339), "err", runErr, "seconds", secs)
	default:
		var stop bool
		next, stop = r.nextTry(j, attempts)
		if !stop && ctx.Err() == nil {
			retryAt = next
		}
		// Plainly an error, every time, with when it is tried next: a job
		// in this state leaves the install without what it makes.
		how := "trying again"
		if stop {
			how = "the next scheduled run tries again"
		}
		r.log.Error("job failed; "+how, "job", j.Name, "due", due.Format(time.RFC3339), "attempt", attempts,
			"next_try", next.Format(time.RFC3339), "err", runErr, "seconds", secs)
	}
	if runErr != nil {
		s := runErr.Error()
		msg = &s
	}
	// Recorded on a fresh context: a shutdown that cancelled the run must
	// still be able to say so (and the next start then tries it again).
	fin, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := r.q.JobRunFinish(fin, store.JobRunFinishParams{Job: j.Name, DueAt: due, Error: msg, RetryAt: next}); err != nil {
		r.log.Error("job run's end could not be recorded", "job", j.Name, "err", err)
	}
	return true, retryAt
}

// safeRun turns a panic in a job into its error: one broken job must not
// take the worker, and every other job, down with it.
func safeRun(ctx context.Context, run func(context.Context) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return run(ctx)
}
