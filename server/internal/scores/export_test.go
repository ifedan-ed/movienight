package scores

import "time"

// SetPause lets a test run batches back to back.
func SetPause(f *Filler, d time.Duration) { f.pause = d }

// SetClock lets a test move the fill's clock (a new day at MDBList).
func SetClock(f *Filler, now func() time.Time) { f.now = now }
