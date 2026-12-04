package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/probe"
)

// How a job paces itself. The distances are in seconds of film and turned
// into segments here, so they stay the same whatever plan.SegmentSeconds
// is.
const (
	// lookahead: a segment this far past the last one made is waited for;
	// further is a seek, and the job restarts there. Waiting for the
	// running ffmpeg is quicker than starting another up to about this far.
	lookahead = 24 / plan.SegmentSeconds
	// pauseAhead and resumeAhead: ffmpeg is paused when it is this many
	// segments ahead of the last one the player asked for (ten minutes)
	// and carries on when the player is within resumeAhead of it (six
	// minutes). The player itself reads up to a few minutes ahead of what
	// it shows (player.js), so this keeps ffmpeg further ahead than that:
	// the player never waits on a segment, and a seek within the next ten
	// minutes finds its segment made. A paused film costs no CPU; its
	// segments on disk are the price (docs/limits.md).
	pauseAhead  = 600 / plan.SegmentSeconds
	resumeAhead = 360 / plan.SegmentSeconds
	// segmentWait is the longest a request waits for its segment (a slow
	// first transcode segment of a 4K file).
	segmentWait = 90 * time.Second
	// pollEvery is how often a waiting request looks for its segment: a
	// segment is served at most this long after ffmpeg finished it (a stat
	// each time, which costs nothing next to the wait itself).
	pollEvery = 20 * time.Millisecond
)

// job is one play's HLS: its folder and the ffmpeg run writing into it.
type job struct {
	key, play, file string
	plan            plan.Plan
	probe           *probe.Probe
	dir             string
	// starts is where each segment begins on the segments' clock, as the
	// playlist lists them: every plan.SegmentSeconds for a transcode, the file's
	// own keyframes for a remux (keyframes.go). firstKey is the remux's
	// first keyframe on that clock, where a run from the start begins.
	starts   []float64
	firstKey float64

	// mu guards the fields below and every start and kill of a run, so two
	// requests for one play never start two ffmpegs. Engine.mu is never
	// waited for while holding it, except briefly to count a transcode.
	mu      sync.Mutex
	run     *run
	last    int // the last segment asked for
	made    int // the highest segment known to be complete in this run
	touched time.Time
	ended   bool // stopped; a request that still holds it starts nothing
}

// run is one ffmpeg process of a job.
type run struct {
	cmd       *exec.Cmd
	start     int // its first segment
	done      chan struct{}
	err       error       // set before done closes
	paused    bool        // stopped with SIGSTOP by the throttle
	killing   atomic.Bool // killed on purpose: its exit is no failure
	transcode bool        // holds one of Engine's transcode slots

	// A remux run writes a piece per keyframe (p0.m4s, p1.m4s, ...), which
	// gatherLocked joins into the segments the playlist lists. These are
	// its place in that: the next piece to look for, the segment being
	// gathered and its pieces so far, the init segment's tracks, and the
	// offset of this run's times from the keyframes' (measured on its
	// first piece: ffmpeg moves a run from the very start a few
	// milliseconds later, for the AAC encoder's priming).
	nextPiece  int
	gathering  int
	pieces     []string
	tracks     fragmentTracks
	offset     float64
	calibrated bool
}

// jobKey is a job's identity, and (hashed) its folder's name. The plan's
// key holds its Quality, so a play's 720p and 480p are two jobs with two
// folders: a segment made at one size is never served for the other.
func jobKey(play string, p plan.Plan) string { return play + "|" + p.Key() }

// Request names one HLS play: the file, the plan and the Movie Night play
// it belongs to (one job per play and plan).
type Request struct {
	File string
	Plan plan.Plan
	Play string
	// At is where the player is expected to start, in seconds (the resume
	// point; 0 for the beginning). Init starts the first run at the segment
	// holding it when no segment has been asked for yet.
	At float64
}

// Playlist is the play's HLS playlist.
func (e *Engine) Playlist(ctx context.Context, r Request) ([]byte, error) {
	p, starts, _, err := e.layout(ctx, r)
	if err != nil {
		return nil, err
	}
	return PlaylistOf(starts, p.Duration), nil
}

// layout is the file's probe and where its segments begin for r's plan
// (job.starts), with the first keyframe for a remux.
func (e *Engine) layout(ctx context.Context, r Request) (*probe.Probe, []float64, float64, error) {
	p, err := e.Probe(ctx, r.File)
	if err != nil {
		return nil, nil, 0, err
	}
	if r.Plan.Mode != plan.Remux {
		return p, gridStarts(p.Duration), 0, nil
	}
	kf, err := e.keyframes.get(ctx, r.File, p)
	if err != nil {
		return nil, nil, 0, err
	}
	return p, remuxStarts(kf, p.StartTime, p.Duration), kf[0] - p.StartTime, nil
}

// jobFor finds or makes the play's job, locked.
func (e *Engine) jobFor(ctx context.Context, r Request) (*job, error) {
	p, starts, firstKey, err := e.layout(ctx, r)
	if err != nil {
		return nil, err
	}
	key := jobKey(r.Play, r.Plan)
	e.mu.Lock()
	j := e.jobs[key]
	if j == nil {
		// The folder: the key hashed, and a number of its own, so a play
		// that comes back while its ended job's folder is still being
		// removed (end runs after the job left the map) gets a new folder
		// that removal can't reach.
		sum := sha256.Sum256([]byte(key))
		e.jobSeq++
		j = &job{key: key, play: r.Play, file: r.File, plan: r.Plan, probe: p, starts: starts, firstKey: firstKey,
			dir: filepath.Join(e.cfg.CacheDir, jobsDir, hex.EncodeToString(sum[:12])+"-"+strconv.FormatUint(e.jobSeq, 10)), made: -1, last: -1}
		e.jobs[key] = j
	}
	e.mu.Unlock()
	j.mu.Lock()
	j.touched = time.Now()
	return j, nil
}

// Init is the path of the play's fMP4 init segment, starting the job when
// it has not run yet.
func (e *Engine) Init(ctx context.Context, r Request) (string, error) {
	j, err := e.jobFor(ctx, r)
	if err != nil {
		return "", err
	}
	path := filepath.Join(j.dir, "init.mp4")
	if j.run == nil || (closed(j.run.done) && !exists(path)) {
		// No segment asked for yet: the run starts where the player is
		// expected to start (r.At, the resume point Movie Night put in the
		// ticket), so a resumed play converts from there at once instead
		// of from 0:00 first. The first segment asked for restarts it
		// elsewhere when it is far off (Start over). Segments are the same
		// whichever run makes them.
		first := j.last
		if first < 0 {
			first = segmentAt(j.starts, r.At)
		}
		if err := e.start(j, first); err != nil {
			e.forgetIdle(j)
			j.mu.Unlock()
			return "", err
		}
	}
	j.mu.Unlock()
	// ffmpeg creates init.mp4 at once but fills it in only as the first
	// segment is finished: the init is complete once that segment is. The
	// player asks for the init and its first segment together, so a seek
	// may restart ffmpeg meanwhile; then the new run's init is waited for.
	for range 4 {
		j.mu.Lock()
		rn := j.run
		j.mu.Unlock()
		first := filepath.Join(j.dir, strconv.Itoa(rn.start)+".m4s")
		_, err := e.wait(ctx, j, rn, first)
		if err == nil {
			return e.wait(ctx, j, rn, path)
		}
		j.mu.Lock()
		replaced := j.run != rn
		j.mu.Unlock()
		if !replaced {
			return "", err
		}
	}
	return "", errors.New("the play kept moving")
}

// Prepare starts the play's job ahead of the player, where it is expected
// to start (r.At), and returns without waiting for a segment. The API
// calls it the moment it answers a watch request, so ffmpeg is already
// making the first segment while the page builds the player, loads hls.js
// and reads the playlist (on the web player, about a third of a second
// of the start). The probe and a remux's keyframes are read here too, so
// the playlist that follows finds them kept.
//
// A job that already has a run is left alone (the player came first, or
// the play was prepared twice); one the player never asks of ends after
// IdleAfter, as any other. ErrBusy when a transcode has no free slot: the
// player's own requests then answer the same.
func (e *Engine) Prepare(ctx context.Context, r Request) error {
	j, err := e.jobFor(ctx, r)
	if err != nil {
		return err
	}
	defer j.mu.Unlock()
	if j.run != nil {
		return nil
	}
	if err := e.start(j, segmentAt(j.starts, r.At)); err != nil {
		e.forgetIdle(j)
		return err
	}
	return nil
}

// Segment is the path of segment n of the play, made when needed: waited
// for when the running ffmpeg is about to write it, otherwise ffmpeg is
// (re)started at n.
func (e *Engine) Segment(ctx context.Context, r Request, n int) (string, error) {
	j, err := e.jobFor(ctx, r)
	if err != nil {
		return "", err
	}
	if n < 0 || n >= len(j.starts) {
		j.mu.Unlock()
		return "", ErrNotFound
	}
	j.last = n
	path := filepath.Join(j.dir, strconv.Itoa(n)+".m4s")
	// A segment on disk is served whichever run made it: every run cuts
	// the film at the same places (keyframes.go), so it is the same film
	// with the same times.
	j.madeLocked()
	if exists(path) {
		j.mu.Unlock()
		return path, nil
	}
	rn := j.run
	running := rn != nil && !closed(rn.done)
	if !running || n < rn.start || n > j.madeLocked()+e.lookahead {
		if err := e.start(j, n); err != nil {
			e.forgetIdle(j)
			j.mu.Unlock()
			return "", err
		}
		rn = j.run
	} else if rn.paused {
		resume(rn)
	}
	j.mu.Unlock()
	return e.wait(ctx, j, rn, path)
}

// wait waits for path to appear while rn runs.
func (e *Engine) wait(ctx context.Context, j *job, rn *run, path string) (string, error) {
	deadline := time.NewTimer(segmentWait)
	defer deadline.Stop()
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		if exists(path) {
			return path, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-deadline.C:
			return "", fmt.Errorf("ffmpeg made nothing in %s", segmentWait)
		case <-rn.done:
			j.mu.Lock()
			if j.run == rn {
				// The last pieces of a run that reached the end.
				j.gatherLocked()
			}
			j.mu.Unlock()
			if exists(path) {
				return path, nil
			}
			if rn.err != nil {
				return "", rn.err
			}
			// ffmpeg finished without it: past the end, or the run was
			// replaced by a seek elsewhere.
			j.mu.Lock()
			replaced := j.run != rn
			j.mu.Unlock()
			if replaced {
				return "", errors.New("the play moved elsewhere")
			}
			return "", ErrNotFound
		case <-tick.C:
			j.mu.Lock()
			if j.run == rn {
				j.gatherLocked()
			}
			j.mu.Unlock()
		}
	}
}

// madeLocked is the highest complete segment of the job's current run,
// found by looking for the next ones on disk (segments appear in order).
// A remux's are joined from the run's pieces first.
func (j *job) madeLocked() int {
	if j.run == nil {
		return -1
	}
	if j.plan.Mode == plan.Remux {
		j.gatherLocked()
		return j.made
	}
	if j.made < j.run.start-1 {
		j.made = j.run.start - 1
	}
	for exists(filepath.Join(j.dir, strconv.Itoa(j.made+1)+".m4s")) {
		j.made++
	}
	return j.made
}

// start replaces the job's ffmpeg with one starting at segment n. j.mu is
// held.
func (e *Engine) start(j *job, n int) error {
	if j.ended {
		return ErrNotFound
	}
	if old := j.run; old != nil {
		kill(old)
	}
	transcode := j.plan.Mode == plan.Transcode
	if transcode {
		e.mu.Lock()
		full := e.transcodes >= e.cfg.MaxTranscodes
		if !full {
			e.transcodes++
		}
		e.mu.Unlock()
		if full {
			return ErrBusy
		}
	}
	release := func() {
		if transcode {
			e.mu.Lock()
			e.transcodes--
			e.mu.Unlock()
		}
	}
	if err := os.MkdirAll(j.dir, 0o755); err != nil {
		release()
		return err
	}
	// Every run writes the init segment again; one from a run killed half
	// way must not be served meanwhile. A killed remux run's pieces go too:
	// the next run numbers its own from 0.
	_ = os.Remove(filepath.Join(j.dir, "init.mp4"))
	if old, _ := filepath.Glob(filepath.Join(j.dir, "p*.m4s*")); len(old) > 0 {
		for _, f := range old {
			_ = os.Remove(f)
		}
	}
	// Where the run starts: a transcode at the segment's grid mark;
	// a remux at the segment's keyframe. ffmpeg's -ss counts from the
	// file's start time, as the segments' clock does, and seeks to the
	// keyframe at or before it: a millisecond past the keyframe lands on
	// it whatever the rounding.
	at := j.starts[n]
	if j.plan.Mode == plan.Remux && n > 0 {
		at += 0.001
	}
	cmd := exec.Command(e.cfg.FFmpeg, hlsArgs(j.file, j.probe, j.plan, n, at, j.dir, e.cfg.HW)...)
	tail := &tailBuffer{max: 4096}
	cmd.Stderr = tail
	// Its own process group, so a kill or a pause reaches ffmpeg alone.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		release()
		return fmt.Errorf("ffmpeg didn't start: %w", err)
	}
	rn := &run{cmd: cmd, start: n, done: make(chan struct{}), transcode: transcode, gathering: n}
	j.run, j.made = rn, n-1
	e.log.Info("media: ffmpeg started", "play", j.play, "mode", j.plan.Mode, "quality", j.plan.Quality, "segment", n)
	go func() {
		err := cmd.Wait()
		release()
		if err != nil && !rn.killing.Load() {
			msg := strings.TrimSpace(tail.String())
			if msg == "" {
				msg = err.Error()
			}
			rn.err = fmt.Errorf("ffmpeg failed: %s", msg)
			e.log.Warn("media: ffmpeg failed", "play", j.play, "mode", j.plan.Mode, "err", msg)
		}
		close(rn.done)
	}()
	return nil
}

// gatherLocked joins the current remux run's finished pieces into
// segments, and counts them in j.made. A piece belongs to the segment whose
// start it is at or past (j.starts); a segment is finished when a piece of
// the next one appears, or the run ended at the end of the film. Pieces
// before the run's first segment (none, unless the seek fell short) are
// dropped. j.mu is held.
func (j *job) gatherLocked() {
	rn := j.run
	if rn == nil || j.plan.Mode != plan.Remux {
		return
	}
	// tol: how far a piece's time may be from its keyframe's, after the
	// offset (the two clocks' rounding: Matroska counts milliseconds).
	const tol = 0.005
	for {
		p := filepath.Join(j.dir, "p"+strconv.Itoa(rn.nextPiece)+".m4s")
		if !exists(p) {
			break
		}
		if rn.tracks == nil {
			// The init segment is complete once the first piece is.
			tr, err := readTracks(filepath.Join(j.dir, "init.mp4"))
			if err != nil {
				return
			}
			rn.tracks = tr
		}
		t, err := pieceStart(p, rn.tracks)
		if err != nil {
			return
		}
		if !rn.calibrated {
			want := j.starts[rn.start]
			if rn.start == 0 {
				want = j.firstKey
			}
			if d := t - want; d > -0.25 && d < 0.25 {
				rn.offset = d
			}
			rn.calibrated = true
		}
		k := segmentOf(j.starts, t-rn.offset, tol)
		rn.nextPiece++
		if k < rn.gathering {
			_ = os.Remove(p)
			continue
		}
		for k > rn.gathering {
			// The piece begins a later segment: the one gathered is done.
			if !j.finishLocked() {
				// No piece of its own (the keyframe list and the file
				// disagree): it can't be made by this run.
				rn.gathering++
			}
		}
		rn.pieces = append(rn.pieces, p)
	}
	if closed(rn.done) && rn.err == nil && !rn.killing.Load() && len(rn.pieces) > 0 {
		// ffmpeg reached the end: what is left is the last segment.
		j.finishLocked()
	}
}

// finishLocked writes the segment being gathered from its pieces and moves
// on to the next. false: it had no pieces. j.mu is held.
func (j *job) finishLocked() bool {
	rn := j.run
	n := rn.gathering
	if len(rn.pieces) == 0 {
		return false
	}
	if err := joinPieces(filepath.Join(j.dir, strconv.Itoa(n)+".m4s"), rn.pieces); err != nil {
		return false
	}
	for _, p := range rn.pieces {
		_ = os.Remove(p)
	}
	rn.pieces = nil
	rn.gathering = n + 1
	j.made = n
	return true
}

// forgetIdle drops a job left with no ffmpeg running (its start was
// refused as busy) and its folder, so it is not counted as a play. j.mu is
// held.
func (e *Engine) forgetIdle(j *job) {
	if j.run != nil && !closed(j.run.done) {
		return
	}
	e.mu.Lock()
	if e.jobs[j.key] == j {
		delete(e.jobs, j.key)
	}
	e.mu.Unlock()
	j.ended = true
	_ = os.RemoveAll(j.dir)
}

// kill kills a run and waits for it to be gone, so its last writes cannot
// land in the folder after the next run started. The owning job's mu is
// held.
func kill(rn *run) {
	if closed(rn.done) {
		return
	}
	rn.killing.Store(true)
	// SIGKILL reaches a paused process too.
	_ = syscall.Kill(-rn.cmd.Process.Pid, syscall.SIGKILL)
	<-rn.done
}

func resume(rn *run) {
	if rn.paused && !closed(rn.done) {
		_ = syscall.Kill(-rn.cmd.Process.Pid, syscall.SIGCONT)
		rn.paused = false
	}
}

// Stop ends every job of a play (the API says the play stopped, or moved
// to another audio track) and removes its folder.
func (e *Engine) Stop(play string) int {
	e.mu.Lock()
	var gone []*job
	for k, j := range e.jobs {
		if j.play == play {
			gone = append(gone, j)
			delete(e.jobs, k)
		}
	}
	e.mu.Unlock()
	for _, j := range gone {
		e.end(j)
	}
	return len(gone)
}

// end kills a job's run and removes its folder; the job is already out of
// the map.
func (e *Engine) end(j *job) {
	j.mu.Lock()
	j.ended = true
	if j.run != nil {
		kill(j.run)
	}
	j.mu.Unlock()
	_ = os.RemoveAll(j.dir)
	e.log.Info("media: play ended", "play", j.play, "mode", j.plan.Mode)
}

// tend runs every second: idle jobs end, and a run far ahead of its
// player pauses until the player catches up.
func (e *Engine) tend() {
	now := time.Now()
	e.mu.Lock()
	all := make([]*job, 0, len(e.jobs))
	for _, j := range e.jobs {
		all = append(all, j)
	}
	e.mu.Unlock()
	for _, j := range all {
		j.mu.Lock()
		idle := now.Sub(j.touched) > e.cfg.IdleAfter
		if rn := j.run; !idle && rn != nil && !closed(rn.done) {
			switch pace(rn.paused, j.madeLocked()-j.last) {
			case pauseRun:
				if syscall.Kill(-rn.cmd.Process.Pid, syscall.SIGSTOP) == nil {
					rn.paused = true
				}
			case resumeRun:
				resume(rn)
			}
		}
		j.mu.Unlock()
		if idle {
			e.mu.Lock()
			if e.jobs[j.key] == j {
				delete(e.jobs, j.key)
			}
			e.mu.Unlock()
			e.end(j)
		}
	}
}

// What tend does with a running ffmpeg.
type paceAction int

const (
	keepRun paceAction = iota
	pauseRun
	resumeRun
)

// pace decides from how many segments the run is ahead of the player's
// last request. The gap between pauseAhead and resumeAhead keeps it from
// stopping and starting ffmpeg every second around one line.
func pace(paused bool, ahead int) paceAction {
	switch {
	case !paused && ahead >= pauseAhead:
		return pauseRun
	case paused && ahead < resumeAhead:
		return resumeRun
	}
	return keepRun
}

func exists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func closed(ch chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// tailBuffer keeps the last max bytes written (ffmpeg's messages).
type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   bytes.Buffer
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b.Write(p)
	if over := t.b.Len() - t.max; over > 0 {
		t.b.Next(over)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.b.String()
}

// segmentAt is the index of the segment holding second t: the last whose
// start is at or before t (0 for t at or before the first, or no segments).
func segmentAt(starts []float64, t float64) int {
	n := 0
	for i, s := range starts {
		if s > t {
			break
		}
		n = i
	}
	return n
}
