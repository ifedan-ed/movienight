package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"movienight/server/internal/media/scan"
)

// WarmKeyframes reads ahead the keyframe lists a first play would wait for:
// those of every video under roots that isn't Matroska (whose Cues are read
// in a millisecond at play time). An MP4's index is read as fast; an AVI,
// or an MP4 whose index can't be read here, takes ffprobe's seeks, half a
// minute for a big film on spinning disks. The media service runs it once
// at start, in the background, one file at a time; a file whose list is
// already kept costs a stat and a small read, so later starts pass quickly.
// It stops when ctx ends.
func (e *Engine) WarmKeyframes(ctx context.Context, roots []string) {
	began := time.Now()
	warmed, kept, failed := 0, 0, 0
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return fs.SkipAll
			}
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				// Housekeeping folders (NAS thumbnails, the recycle bin)
				// and hidden ones hold no films.
				if path != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "@") ||
					strings.HasPrefix(name, "#") || strings.HasPrefix(name, "$") || name == "lost+found") {
					return fs.SkipDir
				}
				return nil
			}
			ext := strings.ToLower(filepath.Ext(name))
			if !scan.VideoExts[ext] || ext == ".mkv" || !d.Type().IsRegular() {
				return nil
			}
			if e.keyframes.has(path) {
				kept++
				return nil
			}
			p, err := e.Probe(ctx, path)
			if err == nil {
				_, err = e.keyframes.get(ctx, path, p)
			}
			if err != nil {
				failed++
				e.log.Warn("media: keyframes not read ahead", "file", path, "err", err)
				return nil
			}
			warmed++
			return nil
		})
	}
	e.log.Info("media: keyframes read ahead", "read", warmed, "already_kept", kept, "failed", failed,
		"took", time.Since(began).Round(time.Second).String())
}

// has says whether the file's keyframe list is kept on disk and still
// matches the file (its size and time).
func (c *keyframeCache) has(file string) bool {
	st, err := os.Stat(file)
	if err != nil {
		return false
	}
	sum := sha256.Sum256([]byte(file))
	b, err := os.ReadFile(filepath.Join(c.dir, hex.EncodeToString(sum[:12])+".json"))
	if err != nil {
		return false
	}
	var l keyframeList
	return json.Unmarshal(b, &l) == nil && l.Version == keyframesVersion && l.Size == st.Size() &&
		l.MTime == st.ModTime().UnixNano()
}
