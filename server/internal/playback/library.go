package playback

// Play here from Movie Night's own libraries: the file is on the media
// service, which plays it directly, remuxed or transcoded as the plan
// (package plan) says. Everything else is the same play as from Jellyfin:
// the same ticket, the same answer, the same reports, resume points and
// "watched at the end". There is just no Jellyfin to tell.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"movienight/server/internal/apierr"
	"movienight/server/internal/cache"
	"movienight/server/internal/clients"
	"movienight/server/internal/images"
	"movienight/server/internal/jsonx"
	"movienight/server/internal/libraries"
	"movienight/server/internal/media/mediaclient"
	"movienight/server/internal/media/plan"
	"movienight/server/internal/media/probe"
	"movienight/server/internal/media/protocol"
	"movienight/server/internal/media/quality"
	"movienight/server/internal/media/sidecar"
	"movienight/server/internal/store"
	"movienight/server/internal/stream"
	"movienight/server/internal/ticket"
	"movienight/server/internal/titles"
)

// libraryFile is the library file to play for the request: the film, or
// the episode asked for (the next one to watch when none is named).
func (s *Service) libraryFile(ctx context.Context, u store.User, media string, tmdbID int, season, episode *int) (*libraries.File, error) {
	if s.library == nil || !s.library.Enabled() {
		return nil, nil
	}
	if media == "movie" {
		return s.library.FileFor(ctx, "movie", tmdbID, nil, nil)
	}
	if season == nil || episode == nil {
		sn, en, ok, err := s.NextEpisode(ctx, u.ID, tmdbID)
		if err != nil || !ok {
			return nil, err
		}
		season, episode = &sn, &en
	}
	return s.library.FileFor(ctx, "tv", tmdbID, season, episode)
}

// itemOf is a library file's item id in a ticket.
func itemOf(f *libraries.File) string { return "lib-" + strconv.FormatInt(f.ID, 10) }

// Too many transcodes: said before the player starts, rather than as a
// failing stream. A lower quality is always a transcode, so a switch to
// one says that is what waits.
var (
	errBusy        = apierr.New(http.StatusServiceUnavailable, "Too many films are being converted right now. Try again in a moment.")
	errBusyQuality = apierr.New(http.StatusServiceUnavailable, "A lower quality has to be converted, and too many films are being converted right now. Try again in a moment.")
)

// watchLibrary is Watch for a library file.
func (s *Service) watchLibrary(ctx context.Context, u store.User, media string, tmdbID int, f *libraries.File,
	r WatchRequest, prev *ticket.Claims) (Watch, error) {
	if prev != nil && prev.Item != itemOf(f) {
		return Watch{}, errNoTicket
	}
	// The subtitle to start with, on a new play: a picture subtitle is
	// burnt in by the plan from the first second.
	var start startSub
	var err error
	burn := r.Burn
	if prev == nil && r.Burn == nil {
		if start, err = s.startSubtitle(ctx, u, media, tmdbID, f.Season, f.Episode, itemOf(f), libraryCandidates(f.Probe),
			probeLanguage(f.Probe, r.Audio)); err != nil {
			return Watch{}, err
		}
		burn = start.burn
	}
	q, err := preset(r.Quality)
	if err != nil {
		return Watch{}, err
	}
	decide := func(q quality.Preset) (plan.Plan, error) {
		pl, err := plan.Decide(f.Probe, r.Caps.plan(), r.Audio, burn, q)
		switch {
		case errors.Is(err, plan.ErrNoAudio):
			return pl, apierr.New(http.StatusUnprocessableEntity, "The file has no such audio track")
		case errors.Is(err, plan.ErrNoSubtitle):
			return pl, apierr.New(http.StatusUnprocessableEntity, "Only picture subtitles are burnt in")
		case err != nil:
			return pl, errNotPlayable
		}
		return pl, nil
	}
	pl, err := decide(q)
	if err != nil {
		return Watch{}, err
	}
	media0 := s.library.Media()
	busy := false
	// The transcode slots are checked before the old stream is stopped, so
	// a switch the media service has no room for leaves the film playing
	// as it was. A play whose own stream is a transcode already holds a
	// slot, which stopping it frees for the new one: it is not refused.
	if pl.Mode == plan.Transcode && !holdsTranscode(prev) {
		if st, err := media0.Status(ctx); err == nil && st.Transcodes >= st.MaxTranscodes {
			switch {
			case pl.Quality == "":
				return Watch{}, errBusy
			case prev != nil:
				return Watch{}, errBusyQuality
			}
			// A new play with a lower quality remembered on this device:
			// the film plays at its own quality rather than not at all if
			// that needs no transcode, and the answer says so (the player
			// shows it), so the person can stop it to save their data.
			orig, err := decide(quality.Original)
			if err != nil {
				return Watch{}, err
			}
			if orig.Mode == plan.Transcode {
				return Watch{}, errBusy
			}
			pl, busy = orig, true
		}
	}
	if prev != nil {
		// The play goes on with other tracks or another quality: its old
		// ffmpeg ends now (the new one starts when the player asks for the
		// new playlist).
		if err := media0.Stop(ctx, prev.Play); err != nil {
			s.log.InfoContext(ctx, "stopping the old play's ffmpeg failed", "err", err)
		}
	}

	p := f.Probe
	out := Watch{Media: media, TMDBID: tmdbID, Key: titles.Key(media, tmdbID), Duration: p.Duration, Source: "library",
		Audio: []Track{}, Subs: []Track{}, Chapters: []Mark{}, Segments: []Stretch{}, Fonts: []string{},
		Qualities: quality.Offer(plan.Source(p)), Quality: pl.Quality, QualityBusy: busy}
	meta, err := s.titles.One(ctx, media, tmdbID)
	if err != nil {
		return Watch{}, err
	}
	out.Title = fmt.Sprintf("%s %d", media, tmdbID)
	if meta != nil && meta.Title != "" {
		out.Title, out.Year = meta.Title, meta.Year
		if meta.BackdropPath != nil && *meta.BackdropPath != "" {
			// This server's copy (internal/images), as the Jellyfin
			// branch's is its image proxy: one origin for the player.
			out.Backdrop = images.URL("", "w1280", *meta.BackdropPath)
		}
	}
	if media == "tv" && f.Season != nil && f.Episode != nil {
		out.Season, out.Episode = f.Season, f.Episode
		out.Title = fmt.Sprintf("%s · S%02dE%02d · %s", out.Title, *f.Season, *f.Episode, s.episodeName(ctx, tmdbID, *f.Season, *f.Episode))
		if next, err := s.libraryNext(ctx, tmdbID, *f.Season, *f.Episode); err != nil {
			s.log.InfoContext(ctx, "reading the next library episode failed", "err", err)
		} else {
			out.Next = next
		}
	}
	for _, c := range p.Chapters {
		out.Chapters = append(out.Chapters, Mark{Start: c.Start, Name: c.Title})
	}
	out.Segments = ChapterSegments(p.Chapters)
	credits := 0
	for _, sg := range out.Segments {
		if sg.Kind == "credits" && (credits == 0 || int(sg.Start) < credits) {
			credits = int(sg.Start)
		}
	}

	if prev != nil {
		out.Play = prev.Play
	} else {
		if out.Play, err = s.startPlay(ctx, u, media, tmdbID, out, s.jellyfinTwin(ctx, u, media, tmdbID, out)); err != nil {
			return Watch{}, err
		}
		if out.Resume, err = s.resumeAt(ctx, u, media, tmdbID, out, 0); err != nil {
			return Watch{}, err
		}
	}
	// With MEDIA_PUBLIC_URL the ticket is signed with the media key and
	// every address is on the media service's public route, so the bytes
	// come straight from the machine with the files (package ticket).
	// Where the player will start: what it said, else the resume point
	// on a new play when the players resume there (ResumeWorth).
	at := 0.0
	switch {
	case r.Start != nil:
		at = *r.Start
	case prev == nil && ResumeWorth(out.Resume, p.Duration):
		at = out.Resume
	}
	claims := ticket.Claims{Member: u.ID, Item: itemOf(f), Source: itemOf(f), Play: out.Play, File: f.Path,
		Plan: pl.String(), Runtime: int(p.Duration), Credits: credits, At: int(max(at, 0))}
	out.Ticket = s.tickets.Sign(claims)
	prefix := stream.LibraryPrefix(s.cfg.Media.PublicURL)
	if pl.Mode == plan.Direct {
		out.Mode, out.URL = "direct", stream.FileURL(prefix, out.Ticket, p.Container)
	} else {
		out.Mode, out.URL = "hls", stream.LibraryHLSURL(prefix, out.Ticket)
		s.prepare(ctx, media0, claims)
	}

	out.Audio, out.Subs = libraryTracks(p, prefix, out.Ticket)
	if pl.Audio >= 0 {
		a := pl.Audio
		out.AudioIdx = &a
	}
	var burnt *int
	if pl.Burn >= 0 {
		b := pl.Burn
		burnt = &b
	}
	if burnt != nil && start.burn == nil {
		// A restart burning a picture subtitle in (start chose nothing).
		start = startSub{}
	}
	if err := s.finishSubtitles(ctx, u, &out, burnt, start, itemOf(f)); err != nil {
		return Watch{}, err
	}
	for _, a := range p.Of("attachment") {
		if isFontFile(a.MimeType, a.FileName) {
			out.Fonts = append(out.Fonts, stream.AttachmentURL(prefix, out.Ticket, a.Index))
		}
	}
	return out, nil
}

// prepareWait bounds the call that starts a play's ffmpeg early: it
// answers as soon as ffmpeg has started (a cold file's probe on spinning
// disks is the slow part, well under a second).
const prepareWait = 10 * time.Second

// prepare tells the media service to start the play's ffmpeg now, so the
// first segment is being made while the player is still being built
// (engine.Prepare). It runs beside the watch answer, never delaying it;
// when it fails, the player's own first request starts ffmpeg as it always
// could, so a failure is only logged.
func (s *Service) prepare(ctx context.Context, media *mediaclient.Client, c ticket.Claims) {
	if media == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	go func() {
		ctx, cancel := context.WithTimeout(ctx, prepareWait)
		defer cancel()
		if err := media.Prepare(ctx, stream.HLSQuery(c)); err != nil {
			s.log.InfoContext(ctx, "starting the play's ffmpeg early failed", "err", err)
		}
	}()
}

// holdsTranscode reports whether the play a restart replaces is itself a
// library transcode (it holds one of the media service's slots).
func holdsTranscode(prev *ticket.Claims) bool {
	if prev == nil || !prev.Library() {
		return false
	}
	pl, err := plan.Parse(prev.Plan)
	return err == nil && pl.Mode == plan.Transcode
}

// plan turns the browser's caps into the decision's.
func (c BrowserCaps) plan() plan.Caps {
	return plan.Caps{DirectContainers: c.DirectContainers, DirectVideo: c.DirectVideo, DirectAudio: c.DirectAudio,
		HLSVideo: c.HLSVideo, HLSAudio: c.HLSAudio, AudioChannels: c.AudioChannels}
}

// ChapterSegments makes Skip buttons from chapters named for an intro, a
// recap, a preview or the credits ("Intro", "Opening", "OP", "End
// Credits", ...), which many releases have. Finding an intro without such
// a chapter (by matching the audio of a show's episodes, as Jellyfin's
// Intro Skipper does) is a later step.
//
// A chapter named for credits in the first half of the file is the opening
// credits ("Country-bound Credits" at 2:25 in Funny Farm): it is an intro,
// so its Skip button says so and it never counts as the end of the film.
func ChapterSegments(chapters []probe.Chapter) []Stretch {
	out := []Stretch{}
	length := 0.0 // the file's length as its chapters give it
	for _, c := range chapters {
		length = max(length, c.End)
	}
	for _, c := range chapters {
		kind := chapterKind(c.Title)
		if kind == "" || c.End <= c.Start {
			continue
		}
		if kind == "credits" && 2*c.Start < length {
			kind = "intro"
		}
		out = append(out, Stretch{Kind: kind, Start: c.Start, End: c.End})
	}
	return out
}

func chapterKind(title string) string {
	t := strings.ToLower(strings.TrimSpace(title))
	switch {
	case t == "":
		return ""
	case t == "intro" || t == "opening" || t == "op" || t == "opening credits" || t == "opening titles" ||
		strings.HasPrefix(t, "intro ") || t == "title sequence":
		return "intro"
	case t == "credits" || t == "end credits" || t == "ending" || t == "ed" || t == "closing credits" ||
		t == "outro" || strings.HasSuffix(t, " credits"):
		return "credits"
	case t == "recap" || t == "previously" || strings.HasPrefix(t, "previously on"):
		return "recap"
	case t == "preview" || t == "next episode" || t == "next time":
		return "preview"
	}
	return ""
}

// libraryTracks lists a library file's audio and subtitle tracks, each
// text or ASS subtitle with the address the player reads it from (under
// prefix: stream.LibraryPrefix). External subtitle files come after the
// file's own streams.
func libraryTracks(p *probe.Probe, prefix, tk string) (audio, subs []Track) {
	audio, subs = []Track{}, []Track{}
	def, _ := p.DefaultAudio()
	for _, st := range p.Of("audio") {
		audio = append(audio, Track{Index: st.Index, Label: streamLabel(st.Title, st.Language, st.Channels, len(audio)+1),
			Language: langPtr(st.Language), Codec: st.Codec, Default: st.Index == def.Index, Channels: st.Channels})
	}
	for _, st := range p.Of("subtitle") {
		forced, hi := subFlags(st.Title)
		forced, hi = forced || st.Forced, hi || st.HI
		t := Track{Index: st.Index, Label: subLabel(st.Language, st.Title, forced, hi, len(subs)+1), Language: langPtr(st.Language),
			Codec: st.Codec, Kind: subKind(st.Codec), Default: st.Default, Forced: forced, HI: hi}
		switch t.Kind {
		case "text":
			u := stream.SubtitleURL(prefix, tk, st.Index, "vtt")
			t.URL = &u
		case "ass":
			u := stream.SubtitleURL(prefix, tk, st.Index, "ass")
			t.URL = &u
		}
		subs = append(subs, t)
	}
	for n, ext := range p.External {
		index := p.ExternalIndex(n)
		t := Track{Index: index, Label: subLabel(ext.Language, ext.Title, ext.Forced, ext.HI, len(subs)+1),
			Language: langPtr(ext.Language), Codec: ext.Codec, Kind: subKind(ext.Codec), Default: ext.Default,
			Forced: ext.Forced, HI: ext.HI, External: true}
		format := "vtt"
		if t.Kind == "ass" {
			format = "ass"
		}
		u := stream.ExternalSubtitleURL(prefix, tk, index, format, ext.Name)
		t.URL = &u
		subs = append(subs, t)
	}
	return distinctTracks(audio), distinctTracks(subs)
}

// libraryCandidates are a library file's subtitles (its own streams, then
// the files beside it) as the choice sees them.
func libraryCandidates(p *probe.Probe) []SubCandidate {
	var out []SubCandidate
	for _, st := range p.Of("subtitle") {
		forced, hi := subFlags(st.Title)
		out = append(out, SubCandidate{Key: trackKey(st.Index), Language: st.Language, Forced: forced || st.Forced,
			HI: hi || st.HI, Picture: subKind(st.Codec) == "image"})
	}
	for n, ext := range p.External {
		out = append(out, SubCandidate{Key: trackKey(p.ExternalIndex(n)), Language: ext.Language, Forced: ext.Forced,
			HI: ext.HI, Picture: subKind(ext.Codec) == "image"})
	}
	return out
}

// probeLanguage is the language of the audio track that plays: the one
// asked for, else the file's default ("" when it names none).
func probeLanguage(p *probe.Probe, audio *int) string {
	def, _ := p.DefaultAudio()
	a := def.Index
	if audio != nil {
		a = *audio
	}
	for _, st := range p.Of("audio") {
		if st.Index == a {
			return st.Language
		}
	}
	return ""
}

func subKind(codec string) string {
	switch {
	case codec == "ass" || codec == "ssa":
		return "ass"
	case plan.IsPictureSub(codec):
		return "image"
	}
	return "text"
}

// streamLabel is an audio track's name in the menu: its language and its
// own title ("English · Commentary"), the sound ("5.1"), else "Track n".
func streamLabel(title, lang string, channels, n int) string {
	var parts []string
	name := sidecar.Name(lang)
	if name != "" {
		parts = append(parts, name)
	} else if lang != "" {
		parts = append(parts, lang)
	}
	if title != "" && !strings.EqualFold(title, name) {
		parts = append(parts, title)
	}
	if channels > 0 {
		switch {
		case channels >= 8:
			parts = append(parts, "7.1")
		case channels >= 6:
			parts = append(parts, "5.1")
		case channels == 1:
			parts = append(parts, "Mono")
		}
	}
	if len(parts) == 0 {
		return fmt.Sprintf("Track %d", n)
	}
	return strings.Join(parts, " · ")
}

func langPtr(l string) *string {
	if l == "" {
		return nil
	}
	return &l
}

// isFontFile: the attachments the player is told about are the ones the
// media service will serve (protocol.FontType).
func isFontFile(mime, name string) bool {
	_, ok := protocol.FontType(mime, name)
	return ok
}

// seasonNamesFor is how long a season's episode names are kept.
const seasonNamesFor = 24 * time.Hour

// episodeName is an episode's name from TMDB ("Episode 3" when TMDB has
// none or fails: the play goes on either way).
func (s *Service) episodeName(ctx context.Context, showID, season, episode int) string {
	names, err := cache.Cached(ctx, s.cache, fmt.Sprintf("mn:season-names:%d:%d", showID, season), cache.Options{TTL: seasonNamesFor},
		func(ctx context.Context) (map[string]string, error) {
			d, err := s.clients.TMDB.Season(ctx, showID, season)
			if err != nil {
				return nil, err
			}
			out := map[string]string{}
			for _, e := range jsonx.List(clients.JSON(d), "episodes") {
				if n, ok := jsonx.Int(e, "episode_number"); ok {
					out[strconv.Itoa(n)] = jsonx.Str(e, "name")
				}
			}
			return out, nil
		})
	if err == nil && names[strconv.Itoa(episode)] != "" {
		return names[strconv.Itoa(episode)]
	}
	return fmt.Sprintf("Episode %d", episode)
}

// libraryNext is the library's next episode after (season, episode).
func (s *Service) libraryNext(ctx context.Context, showID, season, episode int) (*Next, error) {
	eps, err := s.library.Episodes(ctx, showID)
	if err != nil {
		return nil, err
	}
	for _, e := range eps {
		// Specials (season 0) sort first, so they are never "next" after a
		// regular episode.
		if e[0] > season || (e[0] == season && e[1] > episode) {
			return &Next{Season: e[0], Episode: e[1], Title: s.episodeName(ctx, showID, e[0], e[1])}, nil
		}
	}
	return nil, nil
}

// jellyfinTwin is the Jellyfin item of the same film or episode when
// Jellyfin is set up and has it, so the watch recorded at the end also
// marks it played there (its Next Up and resume list stay right), as a
// play from Jellyfin does. "" when there is none; Jellyfin failing costs
// only that mark.
func (s *Service) jellyfinTwin(ctx context.Context, u store.User, media string, tmdbID int, w Watch) string {
	if !s.cfg.JellyfinEnabled() {
		return ""
	}
	id, err := s.findItem(ctx, u, media, tmdbID, w.Season, w.Episode)
	if err != nil {
		s.log.InfoContext(ctx, "Jellyfin's copy of a library play couldn't be looked up", "err", err)
		return ""
	}
	return id
}

// ResumeWorth is the players' rule for resuming on their own (the iPhone
// app's PlayerModel, the phone app's and the website's player): at least
// 30 seconds in, and not in the last 5% (then it starts again from the
// beginning). The media service is told the same, so it starts converting
// where the player will ask.
func ResumeWorth(resume, duration float64) bool {
	return resume >= 30 && (duration <= 0 || resume < duration*0.95)
}
