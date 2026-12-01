package playback

// Movie Night's own player ("Play here"): the title plays in the browser,
// from Movie Night's own library through the media service (library.go)
// when a library has the file, else from Jellyfin through Movie Night
// (package stream), with Jellyfin told where the person got to (package
// jfplay). Either way the watch is recorded here when the film or episode
// is over (recordWatch).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"movienight/server/internal/apierr"
	"movienight/server/internal/cache"
	"movienight/server/internal/crypto"
	"movienight/server/internal/jfplay"
	"movienight/server/internal/jfsync"
	"movienight/server/internal/media/protocol"
	"movienight/server/internal/media/quality"
	"movienight/server/internal/scrobble"
	"movienight/server/internal/store"
	"movienight/server/internal/stream"
	"movienight/server/internal/subtitles"
	"movienight/server/internal/ticket"
	"movienight/server/internal/titles"
)

// JellyfinDevice is a person's own Jellyfin "device": linking their account
// signs in under it, and their plays here run under it, so their Jellyfin
// session stands alone (the Python's users.device_id).
func JellyfinDevice(u store.User) string { return "movienight-" + strconv.Itoa(int(u.ID)) }

// BrowserCaps is what the browser says it decodes (jfplay.Caps for
// Jellyfin's device profile, plan.Caps for a library file), and how many
// audio channels its output has (0: not said).
type BrowserCaps struct {
	DirectContainers, DirectVideo, DirectAudio, HLSVideo, HLSAudio []string
	AudioChannels                                                  int
}

func (c BrowserCaps) jellyfin() jfplay.Caps {
	return jfplay.Caps{DirectContainers: c.DirectContainers, DirectVideo: c.DirectVideo, DirectAudio: c.DirectAudio,
		HLSVideo: c.HLSVideo, HLSAudio: c.HLSAudio}
}

// WatchRequest starts (or restarts) a play in the browser.
type WatchRequest struct {
	Season, Episode *int
	Caps            BrowserCaps
	// Audio picks an audio track; nil keeps the file's default.
	Audio *int
	// Burn is an image subtitle to burn into the picture; nil burns none.
	Burn *int
	// Replace is the ticket of the play this one continues (another audio
	// track, a burnt-in subtitle, another quality, an expired ticket): the
	// same Movie Night play goes on and the old transcode is stopped.
	Replace string
	// Quality is a Quality menu preset's id (quality.Presets); "" plays
	// the file at its own quality.
	Quality string
	// Start is where the player will start, in seconds (0: the beginning);
	// nil means the resume point when the play resumes (ResumeWorth). A
	// library play's ticket carries it, so the media service starts
	// converting there (ticket.Claims.At).
	Start *float64
}

// Track is one audio or subtitle track.
type Track struct {
	Index    int
	Label    string
	Language *string
	Codec    string
	Kind     string // subtitles only: text, ass or image (jfplay.SubtitleKind)
	Default  bool
	Forced   bool
	HI       bool // subtitles: for the hard of hearing (SDH)
	External bool
	Channels int
	URL      *string // subtitles only: where the player reads it (text and ass)
}

// Mark is a chapter.
type Mark struct {
	Start float64
	Name  string
}

// Stretch is a media segment: intro, credits, recap, preview, commercial.
type Stretch struct {
	Kind       string
	Start, End float64
}

// Next is the episode after this one.
type Next struct {
	Season, Episode int
	Title           string
}

// Watch is what the player needs to play.
type Watch struct {
	Ticket   string
	Play     string // Movie Night's play session
	Mode     string // "direct" (the file itself) or "hls"
	URL      string
	Duration float64
	Resume   float64 // where the person left off (0: from the start)
	Title    string
	Year     *int
	Media    string
	TMDBID   int
	Season   *int
	Episode  *int
	Key      string
	ItemID   string
	Backdrop string
	Audio    []Track
	AudioIdx *int
	Subs     []Track
	// Online are the subtitles found online for this file (internal/
	// subtitles), the household's; Search says whether "Search online"
	// can find more.
	Online []subtitles.Track
	Search bool
	// Subtitle is the file's subtitle to start with, SubtitleOnline the
	// stored one (at most one is set; neither: none). On a new play it is
	// PickSubtitle's choice (subpick.go); on a restart, the burnt-in one,
	// as the player keeps its own choice.
	Subtitle       *int
	SubtitleOnline *int64
	Burnt          *int
	Chapters       []Mark
	Segments       []Stretch
	Next           *Next
	Fonts          []string
	// Source is where the file comes from: "library" (Movie Night's own,
	// through the media service) or "jellyfin".
	Source string
	// Qualities are the Quality menu's presets for this file: those that
	// shrink it (none for a small file). Quality is the one this stream is
	// shrunk to, "" when it plays at the file's own quality: also when the
	// asked preset would not shrink this file. QualityBusy: a preset was
	// asked for on a new play, every transcode slot was taken, and the
	// film plays at its own quality instead.
	Qualities   []quality.Preset
	Quality     string
	QualityBusy bool
}

var (
	errNotPlayable = apierr.New(http.StatusUnprocessableEntity, "This file can't be played in a browser")
	errNoTicket    = apierr.New(http.StatusForbidden, "This play has ended. Start it again.")
)

// segmentKinds are Jellyfin's segment types as the player names them.
var segmentKinds = map[string]string{"Intro": "intro", "Outro": "credits", "Recap": "recap", "Preview": "preview", "Commercial": "commercial"}

// watchAuth is whose Jellyfin session the play runs in: the person's own
// token when they linked one, else the install's key.
func (s *Service) watchAuth(u store.User) (jfplay.Auth, error) {
	a := jfplay.Auth{Device: JellyfinDevice(u)}
	if u.JellyfinTokenEnc == nil || *u.JellyfinTokenEnc == "" {
		return a, nil
	}
	token, err := s.keys.Fernet().Decrypt(*u.JellyfinTokenEnc)
	if err != nil {
		// Said plainly, never a silent fall back to the install's key.
		return a, apierr.New(http.StatusConflict, "Your Jellyfin connection needs to be made again (Profile → Jellyfin)")
	}
	a.Token = token
	return a, nil
}

func jellyfinDown(err error) error {
	var je *jfplay.Error
	if errors.As(err, &je) && je.Status == http.StatusUnprocessableEntity {
		return errNotPlayable
	}
	return errJellyfinDown
}

func secs(ticks int64) float64 { return float64(ticks) / jfplay.TicksPerSecond }

// preset is the Quality menu's choice a request names. The API's schema
// already takes only the list's ids; this refuses anything else for any
// other caller, so no unknown value reaches a plan or Jellyfin.
func preset(id string) (quality.Preset, error) {
	q, ok := quality.Lookup(id)
	if !ok {
		return q, apierr.New(http.StatusUnprocessableEntity, "There is no such quality")
	}
	return q, nil
}

// Watch starts a play in the browser: Jellyfin's PlaybackInfo as the
// person, a ticket for the stream, and everything the player shows.
func (s *Service) Watch(ctx context.Context, u store.User, media string, tmdbID int, r WatchRequest) (Watch, error) {
	var prev *ticket.Claims
	if r.Replace != "" {
		c, err := s.tickets.Owned(r.Replace, u.ID)
		if err != nil {
			return Watch{}, errNoTicket
		}
		prev = &c
	}
	// The library's copy first: it plays without Jellyfin, and a file
	// served by Movie Night itself is the one it knows best.
	file, err := s.libraryFile(ctx, u, media, tmdbID, r.Season, r.Episode)
	if err != nil {
		return Watch{}, err
	}
	if file != nil {
		return s.watchLibrary(ctx, u, media, tmdbID, file, r, prev)
	}
	if !s.cfg.JellyfinEnabled() || (prev != nil && prev.Library()) {
		return Watch{}, apierr.New(http.StatusNotFound, "This isn't in the library yet")
	}
	itemID, err := s.findItem(ctx, u, media, tmdbID, r.Season, r.Episode)
	if err != nil {
		return Watch{}, err
	}
	if itemID == "" {
		return Watch{}, apierr.New(http.StatusNotFound, "This isn't in the library yet")
	}
	if prev != nil && jfsync.NormalizeID(prev.Item) != jfsync.NormalizeID(itemID) {
		return Watch{}, errNoTicket
	}
	auth, err := s.watchAuth(u)
	if err != nil {
		return Watch{}, err
	}
	uid := s.libraryUser(u)
	item, err := s.jf.Item(ctx, auth, uid, itemID)
	if err != nil {
		return Watch{}, errJellyfinDown
	}
	if item == nil {
		return Watch{}, apierr.New(http.StatusNotFound, "This isn't in the library yet")
	}

	q, err := preset(r.Quality)
	if err != nil {
		return Watch{}, err
	}
	req := jfplay.InfoRequest{UserID: uid, Caps: r.Caps.jellyfin(), AudioIndex: r.Audio, BurnSubtitle: r.Burn, NoDirect: r.Burn != nil,
		Quality: q}
	info, err := s.jf.PlaybackInfo(ctx, auth, itemID, req)
	if err != nil {
		return Watch{}, jellyfinDown(err)
	}
	src := info.Source
	if err := checkTracks(src, r.Audio, r.Burn); err != nil {
		return Watch{}, err
	}
	// A preset remembered on this device may be larger than this file:
	// then the file plays as it would at Original (its audio copied, its
	// own bitrate), not transcoded to limits it already meets.
	if q.Capped() && !q.Shrinks(jellyfinSource(src)) {
		q, req.Quality = quality.Original, quality.Original
		if info, err = s.jf.PlaybackInfo(ctx, auth, itemID, req); err != nil {
			return Watch{}, jellyfinDown(err)
		}
		src = info.Source
	}
	// A browser plays the file's default audio track only; another one
	// is Jellyfin's HLS with that track (a remux when the codec fits).
	if r.Audio != nil && src.SupportsDirectPlay && *r.Audio != defaultAudio(src) && !req.NoDirect {
		req.NoDirect = true
		if info, err = s.jf.PlaybackInfo(ctx, auth, itemID, req); err != nil {
			return Watch{}, jellyfinDown(err)
		}
		src = info.Source
	}
	// The subtitle to start with, on a new play: a picture subtitle is
	// burnt in from the first second, so it asks Jellyfin once more for
	// that stream here rather than the player restarting it.
	var start startSub
	if prev == nil && r.Burn == nil {
		if start, err = s.startSubtitle(ctx, u, media, tmdbID, item.Season, item.Episode, src.ID, jellyfinCandidates(src),
			streamLanguage(src, req.AudioIndex)); err != nil {
			return Watch{}, err
		}
		if start.burn != nil {
			req.BurnSubtitle, req.NoDirect = start.burn, true
			if info, err = s.jf.PlaybackInfo(ctx, auth, itemID, req); err != nil {
				return Watch{}, jellyfinDown(err)
			}
			src = info.Source
		}
	}
	if prev != nil && prev.PlaySession != "" {
		// The old transcode would otherwise run on until Jellyfin gives
		// up on it. Best effort: the new play does not depend on it.
		if err := s.jf.StopEncoding(ctx, auth, prev.PlaySession); err != nil {
			s.log.InfoContext(ctx, "stopping the old transcode failed", "err", err)
		}
	}

	runtime := src.RunTimeTicks
	if runtime == 0 {
		runtime = item.RunTimeTicks
	}
	out := Watch{Media: media, TMDBID: tmdbID, Key: titles.Key(media, tmdbID), ItemID: itemID, Source: "jellyfin",
		Duration: secs(runtime), Audio: []Track{}, Subs: []Track{}, Chapters: []Mark{}, Segments: []Stretch{}, Fonts: []string{}}
	// Jellyfin itself shrinks the stream to the preset (the request's
	// MaxStreamingBitrate and the profile's size limits); a preset the
	// file already fits in leaves it as it is, as a library play does.
	out.Qualities, out.Quality = quality.Offer(jellyfinSource(src)), q.ID
	out.Title, out.Year = item.Name, item.Year
	if item.Type == "Episode" && item.Season != nil && item.Episode != nil {
		out.Title = fmt.Sprintf("%s · S%02dE%02d · %s", item.SeriesName, *item.Season, *item.Episode, item.Name)
		out.Season, out.Episode = item.Season, item.Episode
	}
	backdropOf := itemID
	if item.SeriesID != "" {
		backdropOf = jfsync.NormalizeID(item.SeriesID)
	}
	out.Backdrop = "/api/v1/img/jf/" + backdropOf + "?kind=Backdrop&w=1280"
	for _, c := range item.Chapters {
		out.Chapters = append(out.Chapters, Mark{Start: secs(c.StartTicks), Name: c.Name})
	}
	credits := 0
	if segs, err := s.jf.Segments(ctx, auth, itemID); err != nil {
		// No segments is the usual case (no Intro Skipper plugin); a failure
		// costs only the Skip buttons.
		s.log.InfoContext(ctx, "reading media segments failed", "err", err)
	} else {
		for _, sg := range segs {
			kind := segmentKinds[sg.Type]
			if kind == "" || sg.EndTicks <= sg.StartTicks {
				continue
			}
			out.Segments = append(out.Segments, Stretch{Kind: kind, Start: secs(sg.StartTicks), End: secs(sg.EndTicks)})
			// The end credits: the first credits segment in the second half
			// (an opening-credits one would mark the watch minutes in).
			if kind == "credits" && 2*jfplay.Seconds(sg.StartTicks) >= jfplay.Seconds(runtime) &&
				(credits == 0 || jfplay.Seconds(sg.StartTicks) < credits) {
				credits = jfplay.Seconds(sg.StartTicks)
			}
		}
	}
	if item.Type == "Episode" && item.SeriesID != "" {
		next, err := s.jf.NextEpisode(ctx, auth, uid, item.SeriesID, itemID)
		if err != nil {
			s.log.InfoContext(ctx, "reading the next episode failed", "err", err)
		} else if next != nil {
			out.Next = &Next{Season: *next.Season, Episode: *next.Episode, Title: next.Name}
		}
	}

	// The Movie Night play: a new one, or the one this continues.
	if prev != nil {
		out.Play = prev.Play
	} else {
		if out.Play, err = s.startPlay(ctx, u, media, tmdbID, out, itemID); err != nil {
			return Watch{}, err
		}
		if out.Resume, err = s.resumeAt(ctx, u, media, tmdbID, out, secs(item.UserData.PlaybackPositionTicks)); err != nil {
			return Watch{}, err
		}
	}

	out.Ticket = s.tickets.Sign(ticket.Claims{Member: u.ID, Item: itemID, Source: src.ID, PlaySession: info.PlaySessionID,
		Device: auth.Device, Play: out.Play, Runtime: jfplay.Seconds(runtime), Credits: credits})
	switch {
	case src.SupportsDirectPlay && !req.NoDirect:
		out.Mode, out.URL = "direct", stream.FileURL(stream.Prefix, out.Ticket, src.Container)
	case src.TranscodingURL != "":
		u, err := stream.HLSURL(out.Ticket, src.TranscodingURL, itemID)
		if err != nil {
			s.log.WarnContext(ctx, "Jellyfin's transcoding address is not one the proxy serves", "err", err)
			return Watch{}, errNotPlayable
		}
		out.Mode, out.URL = "hls", u
	default:
		return Watch{}, errNotPlayable
	}

	out.Audio, out.Subs = tracks(src, out.Ticket)
	a := defaultAudio(src)
	if r.Audio != nil {
		a = *r.Audio
	}
	if a >= 0 {
		out.AudioIdx = &a
	}
	if err := s.finishSubtitles(ctx, u, &out, r.Burn, start, src.ID); err != nil {
		return Watch{}, err
	}
	for _, at := range src.MediaAttachments {
		if isFont(at) {
			out.Fonts = append(out.Fonts, stream.AttachmentURL(stream.Prefix, out.Ticket, at.Index))
		}
	}
	return out, nil
}

// jellyfinSource is what the Quality menu needs of Jellyfin's media
// source: the picture's size and the source's bitrate (the picture's own
// when the source gives none).
func jellyfinSource(src jfplay.Source) quality.Source {
	out := quality.Source{Bitrate: src.Bitrate}
	for _, st := range src.MediaStreams {
		if st.Type == "Video" {
			out.Width, out.Height = st.Width, st.Height
			if out.Bitrate <= 0 {
				out.Bitrate = st.BitRate
			}
			break
		}
	}
	return out
}

// checkTracks refuses an audio track the file does not have, and a burn-in
// of anything but an image subtitle (text is shown by the player, never
// burnt in).
func checkTracks(src jfplay.Source, audio, burn *int) error {
	if audio != nil && !hasStream(src, "Audio", *audio) {
		return apierr.New(http.StatusUnprocessableEntity, "The file has no such audio track")
	}
	if burn == nil {
		return nil
	}
	for _, st := range src.MediaStreams {
		if st.Type == "Subtitle" && st.Index == *burn {
			if jfplay.SubtitleKind(st.Codec, st.IsTextSubtitleStream) != "image" {
				return apierr.New(http.StatusUnprocessableEntity, "Only picture subtitles are burnt in")
			}
			return nil
		}
	}
	return apierr.New(http.StatusUnprocessableEntity, "The file has no such subtitle track")
}

func hasStream(src jfplay.Source, kind string, index int) bool {
	for _, st := range src.MediaStreams {
		if st.Type == kind && st.Index == index {
			return true
		}
	}
	return false
}

// defaultAudio is the track a browser plays from the file: Jellyfin's
// default, else the first flagged default, else the first (-1: none).
func defaultAudio(src jfplay.Source) int {
	if src.DefaultAudioStreamIndex != nil && hasStream(src, "Audio", *src.DefaultAudioStreamIndex) {
		return *src.DefaultAudioStreamIndex
	}
	first := -1
	for _, st := range src.MediaStreams {
		if st.Type != "Audio" {
			continue
		}
		if st.IsDefault {
			return st.Index
		}
		if first < 0 {
			first = st.Index
		}
	}
	return first
}

func label(st jfplay.MediaStream, n int) string {
	switch {
	case st.DisplayTitle != "":
		return st.DisplayTitle
	case st.Title != "":
		return st.Title
	case st.Language != "":
		return st.Language
	}
	return fmt.Sprintf("Track %d", n)
}

// tracks lists the audio and subtitle tracks, each text or ASS subtitle
// with the proxy address the player reads it from.
func tracks(src jfplay.Source, tk string) (audio, subs []Track) {
	audio, subs = []Track{}, []Track{}
	defSub := -1
	if src.DefaultSubtitleStreamIndex != nil {
		defSub = *src.DefaultSubtitleStreamIndex
	}
	defAudio := defaultAudio(src)
	for _, st := range src.MediaStreams {
		var lang *string
		if l := strings.ToLower(st.Language); l != "" {
			lang = &l
		}
		switch st.Type {
		case "Audio":
			audio = append(audio, Track{Index: st.Index, Label: label(st, len(audio)+1), Language: lang, Codec: st.Codec,
				Default: st.Index == defAudio, Channels: st.Channels})
		case "Subtitle":
			forced, hi := jellyfinFlags(st)
			t := Track{Index: st.Index, Label: jellyfinSubLabel(st, forced, hi, len(subs)+1), Language: lang, Codec: st.Codec,
				Kind: jfplay.SubtitleKind(st.Codec, st.IsTextSubtitleStream), Default: st.Index == defSub,
				Forced: forced, HI: hi, External: st.IsExternal}
			switch t.Kind {
			case "text":
				u := stream.SubtitleURL(stream.Prefix, tk, st.Index, "vtt")
				t.URL = &u
			case "ass":
				u := stream.SubtitleURL(stream.Prefix, tk, st.Index, "ass")
				t.URL = &u
			}
			subs = append(subs, t)
		}
	}
	return distinctTracks(audio), distinctTracks(subs)
}

// distinctTracks numbers track labels that would read the same (two
// "English · Commentary" audio tracks, two "English" subtitles).
func distinctTracks(subs []Track) []Track {
	labels := make([]string, len(subs))
	for i, t := range subs {
		labels[i] = t.Label
	}
	for i, l := range distinctLabels(labels) {
		subs[i].Label = l
	}
	return subs
}

// jellyfinFlags is whether a Jellyfin subtitle is forced or for the hard
// of hearing: Jellyfin's flags (read from a file's name too: Bazarr's
// "Film.en.forced.srt", "Film.en.hi.srt"), or its title saying so.
func jellyfinFlags(st jfplay.MediaStream) (forced, hi bool) {
	f1, h1 := subFlags(st.Title)
	f2, h2 := subFlags(st.DisplayTitle)
	return st.IsForced || f1 || f2, st.IsHearingImpaired || h1 || h2
}

// jellyfinSubLabel is a Jellyfin subtitle's label (subLabel): Jellyfin's
// own DisplayTitle carries the format and "External", so the label is
// made from the language and the track's title; the DisplayTitle stands in
// only when neither is there.
func jellyfinSubLabel(st jfplay.MediaStream, forced, hi bool, n int) string {
	title := st.Title
	if st.Language == "" && title == "" {
		title = st.DisplayTitle
	}
	return subLabel(st.Language, title, forced, hi, n)
}

// jellyfinCandidates are a Jellyfin source's subtitles as the choice sees
// them.
func jellyfinCandidates(src jfplay.Source) []SubCandidate {
	var out []SubCandidate
	for _, st := range src.MediaStreams {
		if st.Type != "Subtitle" {
			continue
		}
		forced, hi := jellyfinFlags(st)
		out = append(out, SubCandidate{Key: trackKey(st.Index), Language: st.Language, Forced: forced, HI: hi,
			Picture: jfplay.SubtitleKind(st.Codec, st.IsTextSubtitleStream) == "image"})
	}
	return out
}

// streamLanguage is the language of the audio track that plays: the one
// asked for, else the source's default ("" when it names none).
func streamLanguage(src jfplay.Source, audio *int) string {
	a := defaultAudio(src)
	if audio != nil {
		a = *audio
	}
	for _, st := range src.MediaStreams {
		if st.Type == "Audio" && st.Index == a {
			return st.Language
		}
	}
	return ""
}

// startSub is the subtitle a new play starts with: a file track or a
// stored online one (key), the stored tracks it was chosen among, and the
// picture subtitle to burn in when that is the one.
type startSub struct {
	key    string
	online []subtitles.Track
	burn   *int
}

// startSubtitle chooses a new play's subtitle (subpick.go) among the
// file's tracks and those found online for it. file is the media source
// (a ticket's Source), as online subtitles and picks are filed.
func (s *Service) startSubtitle(ctx context.Context, u store.User, media string, tmdbID int, season, episode *int,
	file string, cands []SubCandidate, audio string) (startSub, error) {
	var out startSub
	online, err := s.onlineTracks(ctx, u, media, tmdbID, season, episode, file)
	if err != nil {
		return out, err
	}
	out.online = online
	for _, t := range online {
		cands = append(cands, SubCandidate{Key: onlineKey(t.ID), Language: t.Language, HI: t.HearingImpaired, Online: true})
	}
	if out.key, err = s.chooseSubtitle(ctx, u, media, tmdbID, file, cands, audio); err != nil {
		return out, err
	}
	for _, c := range cands {
		if c.Key == out.key && c.Picture {
			n, _ := keyIndex(c.Key)
			out.burn = &n
		}
	}
	return out, nil
}

// onlineTracks are the subtitles found online for a file.
func (s *Service) onlineTracks(ctx context.Context, u store.User, media string, tmdbID int, season, episode *int,
	file string) ([]subtitles.Track, error) {
	if s.online == nil {
		return nil, nil
	}
	it := subtitles.Item{Media: media, TMDBID: tmdbID, File: ticket.Claims{Source: file}}
	if media == "tv" {
		it.Season, it.Episode = season, episode
	}
	return s.online.List(ctx, u, it)
}

func onlineKey(id int64) string { return "o" + strconv.FormatInt(id, 10) }

// finishSubtitles fills a Watch answer's subtitles: the stored online
// tracks, whether Search online works, and the one to start with (the
// burnt-in one on a restart; start's choice on a new play).
func (s *Service) finishSubtitles(ctx context.Context, u store.User, out *Watch, burn *int, start startSub, file string) error {
	out.Search = s.online != nil && s.online.Enabled()
	out.Online = start.online
	if burn != nil || start.burn != nil {
		b := burn
		if b == nil {
			b = start.burn
		}
		out.Burnt, out.Subtitle = b, b
	} else if n, ok := keyIndex(start.key); ok {
		out.Subtitle = &n
	} else if strings.HasPrefix(start.key, "o") {
		id, err := strconv.ParseInt(start.key[1:], 10, 64)
		if err == nil {
			out.SubtitleOnline = &id
		}
	}
	if out.Online == nil {
		// A restart chose nothing, but the player lists the stored tracks
		// on every answer.
		var err error
		if out.Online, err = s.onlineTracks(ctx, u, out.Media, out.TMDBID, out.Season, out.Episode, file); err != nil {
			return err
		}
	}
	if out.Online == nil {
		out.Online = []subtitles.Track{}
	}
	return nil
}

// isFont: the same rule as for library files (protocol.FontType); the
// stream proxy serves Jellyfin's attachments with a font type too.
func isFont(a jfplay.Attachment) bool {
	_, ok := protocol.FontType(a.MimeType, a.FileName)
	return ok
}

// startPlay records a new Movie Night play, closing any open one: a person
// plays one thing at a time.
func (s *Service) startPlay(ctx context.Context, u store.User, media string, tmdbID int, w Watch, itemID string) (string, error) {
	if err := s.q.PlaySessionCloseOpen(ctx, u.ID); err != nil {
		return "", err
	}
	kind := "episode"
	if media == "movie" {
		kind = "movie"
	}
	ps, err := s.q.PlaySessionCreate(ctx, store.PlaySessionCreateParams{ID: crypto.NewToken(24), UserID: u.ID, MediaType: kind,
		TmdbID: ptr32(tmdbID), Season: i32(w.Season), Episode: i32(w.Episode), Title: w.Title,
		JellyfinItemID: itemID})
	if err != nil {
		return "", err
	}
	return ps.ID, nil
}

// resumeAt is where the person left off: Jellyfin's resume point when it
// has one (jellyfin, in seconds; 0 for none or a library play), else Movie
// Night's own (watch_progress: Kodi, the Jellyfin plugin, an earlier play
// here).
func (s *Service) resumeAt(ctx context.Context, u store.User, media string, tmdbID int, w Watch, jellyfin float64) (float64, error) {
	if jellyfin > 0 {
		return jellyfin, nil
	}
	kind := "episode"
	if media == "movie" {
		kind = "movie"
	}
	key := scrobble.ProgressKey(kind, int32(tmdbID), i32(w.Season), i32(w.Episode))
	p, err := s.q.ResumeFor(ctx, store.ResumeForParams{UserID: u.ID, Media: media, MovieKey: key, TmdbID: int32(tmdbID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	// For a show the latest started episode comes back: only this one's
	// position counts.
	if p.Key != key {
		return 0, nil
	}
	return float64(p.PositionS), nil
}

// ---------------------------------------------------------------------------
// Reports from the player
// ---------------------------------------------------------------------------

// Report is the player saying where it is.
type Report struct {
	Ticket   string
	Event    string // start, progress, pause, stop
	Position float64
	// Duration is the player's own idea of the length, used only when
	// Jellyfin named none.
	Duration   float64
	Paused     bool
	Audio      *int
	Subtitle   *int
	Transcoded bool
}

// WatchedAtEnd is the rule for recording the watch when a play stops: past
// scrobble.DoneShare (90 %) of the runtime, or into the credits when their
// start is known (Jellyfin's credits segment, or a library file's chapter
// named for the credits). A credits start in the first half of a known
// runtime is opening credits (a chapter such as "Country-bound Credits"
// two minutes in), never the end: it is ignored, so stopping early keeps
// the place instead of recording the watch and clearing it.
func WatchedAtEnd(position, runtime, credits float64) bool {
	if position <= 0 {
		return false
	}
	if credits > 0 && (runtime <= 0 || credits >= runtime/2) && position >= credits {
		return true
	}
	return runtime > 0 && position >= scrobble.DoneShare*runtime
}

var reportEvents = map[string]jfplay.Event{"start": jfplay.Started, "progress": jfplay.Progressed,
	"pause": jfplay.Progressed, "stop": jfplay.Stopped}

// WatchReport takes one report: Jellyfin hears it (so its resume point
// and Continue watching follow), Movie Night keeps the position (Home's
// Up next, the resume prompt), and a stop at the end records the watch.
// It answers whether the watch was recorded.
func (s *Service) WatchReport(ctx context.Context, u store.User, r Report) (bool, error) {
	c, err := s.tickets.Owned(r.Ticket, u.ID)
	if err != nil {
		return false, errNoTicket
	}
	ev, ok := reportEvents[r.Event]
	if !ok {
		return false, apierr.New(http.StatusUnprocessableEntity, "Unknown event")
	}
	if c.Library() {
		if ev == jfplay.Stopped && s.library != nil && s.library.Media() != nil {
			// The play's ffmpeg ends now rather than when it goes idle.
			// Best effort: an idle job ends by itself within minutes.
			if err := s.library.Media().Stop(ctx, c.Play); err != nil {
				s.log.InfoContext(ctx, "stopping the play's ffmpeg failed", "err", err)
			}
		}
	} else if err := s.reportJellyfin(ctx, u, c, ev, r); err != nil {
		return false, err
	}

	ps, err := s.q.PlaySessionGet(ctx, store.PlaySessionGetParams{ID: c.Play, UserID: u.ID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && ps.TmdbID == nil) {
		return false, nil // a play whose record is gone: nothing more to keep
	}
	if err != nil {
		return false, err
	}
	runtime := float64(c.Runtime)
	if runtime == 0 {
		runtime = r.Duration
	}
	key := scrobble.ProgressKey(ps.MediaType, *ps.TmdbID, ps.Season, ps.Episode)
	if ev == jfplay.Stopped && WatchedAtEnd(r.Position, runtime, float64(c.Credits)) {
		if err := s.q.ProgressClear(ctx, store.ProgressClearParams{UserID: u.ID, Key: key}); err != nil {
			return false, err
		}
		// History, the watchlist and Jellyfin's played mark; once per play.
		if err := s.recordWatch(ctx, u, c.Play); err != nil {
			return false, err
		}
		s.cache.Forget(ctx, cache.ContinueKey(u.ID))
		return true, nil
	}
	state := "playing"
	switch {
	case ev == jfplay.Stopped:
		state = "stopped"
	case r.Paused || r.Event == "pause":
		state = "paused"
	}
	if state != "playing" {
		s.saveTwinPosition(ctx, u, c, ps, r.Position)
	}
	title, epTitle := ps.Title, (*string)(nil)
	if ps.MediaType == "episode" {
		// The play's title is "Show · S01E02 · Episode name".
		parts := strings.Split(ps.Title, " · ")
		title, epTitle = parts[0], &parts[len(parts)-1]
	}
	var dur *int32
	if runtime > 0 {
		d := int32(runtime)
		dur = &d
	}
	client, device := "Movie Night", "Browser"
	var item *string
	if !c.Library() {
		id := jfsync.NormalizeID(c.Item)
		item = &id
	}
	if err := s.q.ProgressSave(ctx, store.ProgressSaveParams{UserID: u.ID, Key: key, MediaType: ps.MediaType,
		TmdbID: *ps.TmdbID, Season: ps.Season, Episode: ps.Episode, Title: title, EpisodeTitle: epTitle,
		PositionS: int32(r.Position), DurationS: dur, State: state, Client: &client, Device: &device,
		JellyfinItemID: item}); err != nil {
		return false, err
	}
	if ev != jfplay.Progressed {
		// Up next moves on a start or a stop; every 10 s would only churn
		// the cache.
		s.cache.Forget(ctx, cache.ContinueKey(u.ID))
	}
	if ev == jfplay.Stopped {
		// Stopped before the end: the play is over, its watch not recorded.
		// A play closed already (recorded, or replaced by a newer one)
		// stays as it is.
		now, outcome := s.now().UTC(), "not_finished"
		_, err := s.q.PlaySessionFinish(ctx, store.PlaySessionFinishParams{ID: ps.ID, UserID: u.ID, FinishedAt: &now, Outcome: &outcome})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
	}
	return false, nil
}

// saveTwinPosition gives Jellyfin's copy of a library play (the same film
// or episode, jellyfinTwin) the place the person paused or stopped at, so
// Jellyfin's resume point, and with it Infuse's and Kodi's when they play
// through Jellyfin, carries on from where Movie Night left off. A Jellyfin
// play needs nothing here: Jellyfin hears its reports (reportJellyfin).
// Only on a pause or a stop: those are where a person leaves a film, and
// the resume point is one call each time. A failure is logged; the
// position is kept here either way.
func (s *Service) saveTwinPosition(ctx context.Context, u store.User, c ticket.Claims, ps store.PlaySession, position float64) {
	if !c.Library() || ps.JellyfinItemID == "" || u.JellyfinUserID == nil || s.jf == nil {
		return
	}
	if err := s.jf.SavePosition(ctx, *u.JellyfinUserID, ps.JellyfinItemID, jfplay.Ticks(position)); err != nil {
		s.log.WarnContext(ctx, "saving the Jellyfin resume point of a library play failed", "user", u.ID, "err", err)
	}
}

// reportJellyfin tells Jellyfin where a Jellyfin play is. Jellyfin's
// records are a courtesy next to Movie Night's own: a failure is logged,
// and the report still counts here.
func (s *Service) reportJellyfin(ctx context.Context, u store.User, c ticket.Claims, ev jfplay.Event, r Report) error {
	auth, err := s.watchAuth(u)
	if err != nil {
		return err
	}
	auth.Device = c.Device
	ticks := jfplay.Ticks(r.Position)
	if err := s.jf.Report(ctx, auth, ev, jfplay.Progress{ItemID: c.Item, MediaSourceID: c.Source, PlaySessionID: c.PlaySession,
		PositionTicks: ticks, Paused: r.Paused || r.Event == "pause", AudioIndex: r.Audio, SubtitleIndex: r.Subtitle,
		Transcoded: r.Transcoded}); err != nil {
		s.log.WarnContext(ctx, "reporting playback to Jellyfin failed", "user", u.ID, "err", err)
	}
	if auth.Token == "" && u.JellyfinUserID != nil && ev != jfplay.Started {
		// The install's key plays as no Jellyfin user, so the person's
		// resume point is set by hand.
		if err := s.jf.SavePosition(ctx, *u.JellyfinUserID, c.Item, ticks); err != nil {
			s.log.WarnContext(ctx, "saving the Jellyfin resume point failed", "user", u.ID, "err", err)
		}
	}
	return nil
}
