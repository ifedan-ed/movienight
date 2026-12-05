package schema

// ---- Scrobbles and the Jellyfin plugin (rw/devices) ----

// ScrobbleIn is a finished watch reported by another app (the Kodi add-on,
// etc.).
type ScrobbleIn struct {
	_         struct{} `additionalProperties:"true"`
	MediaType string   `json:"media_type" enum:"movie,episode"`
	TMDBID    *int     `json:"tmdb_id,omitempty" exclusiveMinimum:"0" nullable:"true" doc:"movie id, or the show's id for an episode"`
	IMDbID    *string  `json:"imdb_id,omitempty" pattern:"^tt\\d{5,10}$" nullable:"true"`
	TVDBID    *int     `json:"tvdb_id,omitempty" exclusiveMinimum:"0" nullable:"true" doc:"the show's TheTVDB id, for libraries scraped from TheTVDB"`
	Title     *string  `json:"title,omitempty" maxLength:"500" nullable:"true"`
	Season    *int     `json:"season,omitempty" minimum:"0" maximum:"2147483647" nullable:"true"`
	Episode   *int     `json:"episode,omitempty" minimum:"0" maximum:"2147483647" nullable:"true"`
	WatchedAt *string  `json:"watched_at,omitempty" maxLength:"40" nullable:"true"`
	Source    string   `json:"source,omitempty" default:"api" pattern:"^[a-z0-9_-]{1,30}$"`
	Ref       *string  `json:"ref,omitempty" maxLength:"500" nullable:"true" doc:"the sender's own id for this play, to avoid duplicates"`
}

// ScrobbleOut says whether the watch was new.
type ScrobbleOut struct {
	Ok       bool    `json:"ok" default:"true" required:"false"`
	Recorded bool    `json:"recorded"`
	Detail   *string `json:"detail" required:"false" nullable:"true"`
}

// JellyfinPluginItem is a film or episode as the Movie Night plugin for
// Jellyfin sends it. Texts up to REPORTED_MAX_CHARS (500), whole numbers up
// to the database's range: the plugin never retries a refusal, so nothing
// real may be refused.
type JellyfinPluginItem struct {
	_          struct{} `additionalProperties:"true"`
	ID         string   `json:"id" pattern:"^[0-9a-fA-F-]{32,36}$"`
	Type       string   `json:"type" enum:"Movie,Episode"`
	Name       string   `json:"name,omitempty" maxLength:"500"`
	SeriesID   *string  `json:"series_id,omitempty" pattern:"^[0-9a-fA-F-]{32,36}$" nullable:"true"`
	SeriesName *string  `json:"series_name,omitempty" maxLength:"500" nullable:"true"`
	Season     *int     `json:"season,omitempty" minimum:"0" maximum:"2147483647" nullable:"true"`
	Episode    *int     `json:"episode,omitempty" minimum:"0" maximum:"2147483647" nullable:"true"`
	Year       *int     `json:"year,omitempty" minimum:"0" maximum:"2147483647" nullable:"true"`
	RuntimeS   *int     `json:"runtime_s,omitempty" minimum:"0" maximum:"2147483647" nullable:"true"`
	TMDB       *string  `json:"tmdb,omitempty" maxLength:"500" nullable:"true"`
	IMDb       *string  `json:"imdb,omitempty" maxLength:"500" nullable:"true"`
	TVDB       *string  `json:"tvdb,omitempty" maxLength:"500" nullable:"true"`
	SeriesTMDB *string  `json:"series_tmdb,omitempty" maxLength:"500" nullable:"true"`
	SeriesIMDb *string  `json:"series_imdb,omitempty" maxLength:"500" nullable:"true"`
	SeriesTVDB *string  `json:"series_tvdb,omitempty" maxLength:"500" nullable:"true"`
}

// JellyfinPluginEvent is one playback or played-state event.
type JellyfinPluginEvent struct {
	_                  struct{}           `additionalProperties:"true"`
	Event              string             `json:"event" enum:"start,progress,pause,stop,played,unplayed"`
	UserID             string             `json:"user_id" pattern:"^[0-9a-fA-F-]{32,36}$" doc:"the Jellyfin user"`
	Item               JellyfinPluginItem `json:"item"`
	PositionS          *int               `json:"position_s,omitempty" minimum:"0" maximum:"2147483647" nullable:"true"`
	PlayedToCompletion bool               `json:"played_to_completion,omitempty" default:"false"`
	LastPlayed         *string            `json:"last_played,omitempty" maxLength:"40" nullable:"true"`
	Client             *string            `json:"client,omitempty" maxLength:"500" nullable:"true" doc:"the app, e.g. Kodi or Jellyfin Web"`
	Device             *string            `json:"device,omitempty" maxLength:"500" nullable:"true"`
}

// ---- Play info (rw/devices) ----

// PlayInfo is what a Play button needs before it opens one of Movie
// Night's players.
type PlayInfo struct {
	Available bool    `json:"available"`
	InLibrary bool    `json:"in_library" required:"false" doc:"Movie Night's own library has it (the player plays that copy); otherwise Jellyfin's is played"`
	Title     *string `json:"title" required:"false" nullable:"true"`
	Season    *int    `json:"season" required:"false" nullable:"true"`
	Episode   *int    `json:"episode" required:"false" nullable:"true"`
	// Phone app builds from before 2026-11-28 offered outside players
	// (VLC, Infuse) for a title Jellyfin has. in_jellyfin false sends them
	// straight to the app's own player; the empty lists keep the oldest
	// builds, which read them without checking, from failing.
	InJellyfin bool     `json:"in_jellyfin" doc:"always false (app builds before 2026-11-28 then open their own player)"`
	Players    []string `json:"players" nullable:"false" doc:"always empty (app builds before 2026-11-28 read it)"`
	Subtitles  []string `json:"subtitles" nullable:"false" doc:"always empty (app builds before 2026-11-28 read it)"`
}

// ---- Movie Night's own player: "Play here" (rw/devices) ----

// WatchCaps is what the browser can decode, as it measured it: the file
// itself in a <video> element, and HLS through hls.js or Safari.
type WatchCaps struct {
	DirectContainers []string `json:"direct_containers" enum:"mp4,webm,mkv" maxItems:"4" doc:"containers the player plays as a file (mkv: the phone app's mpv and the Android TV app's Media3)"`
	DirectVideo      []string `json:"direct_video" enum:"h264,hevc,av1,vp9,vp8" maxItems:"8"`
	DirectAudio      []string `json:"direct_audio" enum:"aac,mp3,opus,flac,ac3,eac3,vorbis,alac,dts,truehd" maxItems:"12"`
	HLSVideo         []string `json:"hls_video" enum:"h264,hevc,av1,vp9,vp8" maxItems:"8"`
	HLSAudio         []string `json:"hls_audio" enum:"aac,mp3,opus,flac,ac3,eac3,vorbis,alac,dts,truehd" maxItems:"12"`
	AudioChannels    int      `json:"audio_channels,omitempty" required:"false" minimum:"0" maximum:"32" doc:"the audio output's channels (AudioContext maxChannelCount); 6 or more keeps surround sound in a library transcode"`
}

// WatchIn starts a play in the browser, or restarts one with another audio
// track or a burnt-in picture subtitle (replace: the play's ticket).
type WatchIn struct {
	_            struct{}  `additionalProperties:"true"`
	Season       *int      `json:"season,omitempty" minimum:"0" maximum:"2147483647" nullable:"true"`
	Episode      *int      `json:"episode,omitempty" minimum:"0" maximum:"2147483647" nullable:"true"`
	Caps         WatchCaps `json:"caps"`
	Audio        *int      `json:"audio,omitempty" minimum:"0" maximum:"100000" nullable:"true" doc:"audio track index; the file's default when left out"`
	BurnSubtitle *int      `json:"burn_subtitle,omitempty" minimum:"0" maximum:"100000" nullable:"true" doc:"a picture subtitle (PGS, VobSub) to burn into the video"`
	StartS       *float64  `json:"start_s,omitempty" minimum:"0" maximum:"1000000" nullable:"true" doc:"where the player will start, in seconds (0: from the beginning, as Start over); omitted, the resume point when the play resumes. The media service starts converting there"`
	Replace      *string   `json:"replace,omitempty" maxLength:"2000" nullable:"true" doc:"the ticket of the play this continues"`
	// The enum is quality.IDs(), kept in step by a test (schema_test.go).
	Quality *string `json:"quality,omitempty" enum:"1080p,720p,480p" nullable:"true" doc:"a Quality preset the server shrinks the stream to (watch answer's qualities); left out plays the file at its own quality"`
}

// WatchQuality is one Quality menu preset (quality.Presets).
type WatchQuality struct {
	ID      string `json:"id" doc:"what the watch request's quality takes"`
	Width   int    `json:"width" doc:"the picture fits in width x height"`
	Height  int    `json:"height"`
	Bitrate int    `json:"bitrate" doc:"the whole stream's ceiling, bits per second"`
}

// WatchTrack is one audio or subtitle track.
type WatchTrack struct {
	Index    int     `json:"index"`
	Label    string  `json:"label"`
	Language *string `json:"language" required:"false" nullable:"true"`
	Codec    string  `json:"codec"`
	Kind     string  `json:"kind,omitempty" required:"false" doc:"subtitles: text, ass or image"`
	Default  bool    `json:"default"`
	Forced   bool    `json:"forced,omitempty" required:"false"`
	HI       bool    `json:"hearing_impaired,omitempty" required:"false" doc:"subtitles: for the hard of hearing (SDH)"`
	External bool    `json:"external,omitempty" required:"false"`
	Channels int     `json:"channels,omitempty" required:"false"`
	URL      *string `json:"url,omitempty" required:"false" nullable:"true" doc:"subtitles: where the player reads a text or ASS track"`
}

// WatchChapter is one chapter.
type WatchChapter struct {
	Start float64 `json:"start_s"`
	Name  string  `json:"name"`
}

// WatchSegment is a marked stretch (Jellyfin's media segments).
type WatchSegment struct {
	Kind  string  `json:"kind" enum:"intro,credits,recap,preview,commercial"`
	Start float64 `json:"start_s"`
	End   float64 `json:"end_s"`
}

// WatchNext is the episode after this one.
type WatchNext struct {
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Title   string `json:"title"`
}

// WatchOut is everything the player needs.
type WatchOut struct {
	Ticket         string           `json:"ticket" doc:"the stream ticket: in every stream address and every report"`
	PlayID         string           `json:"play_id"`
	Mode           string           `json:"mode" enum:"direct,hls"`
	URL            string           `json:"url"`
	DurationS      float64          `json:"duration_s"`
	ResumeS        float64          `json:"resume_s" doc:"where the person left off; 0 from the start"`
	Title          string           `json:"title"`
	Year           *int             `json:"year,omitempty" required:"false"`
	MediaType      string           `json:"media_type"`
	TMDBID         int              `json:"tmdb_id"`
	Season         *int             `json:"season" required:"false" nullable:"true"`
	Episode        *int             `json:"episode" required:"false" nullable:"true"`
	Key            string           `json:"key"`
	ItemID         string           `json:"jellyfin_item_id"`
	Backdrop       string           `json:"backdrop"`
	Audio          []WatchTrack     `json:"audio" nullable:"false"`
	AudioIndex     *int             `json:"audio_index" required:"false" nullable:"true"`
	Subtitles      []WatchTrack     `json:"subtitles" nullable:"false"`
	Subtitle       *int             `json:"subtitle_index" required:"false" nullable:"true" doc:"the file's subtitle to start with: the one picked for this title before, else the person's language and subtitle mode; on a restart, the burnt-in one"`
	SubtitleOnline *int64           `json:"subtitle_online_id,omitempty" required:"false" nullable:"true" doc:"the stored online subtitle to start with instead (online_subtitles)"`
	Online         []OnlineSubtitle `json:"online_subtitles" nullable:"false" doc:"subtitles found online for this file, the household's"`
	Search         bool             `json:"subtitle_search" doc:"Search online can find more (a subtitle source is set up)"`
	BurntIndex     *int             `json:"burnt_subtitle" required:"false" nullable:"true"`
	Chapters       []WatchChapter   `json:"chapters" nullable:"false"`
	Segments       []WatchSegment   `json:"segments" nullable:"false"`
	Next           *WatchNext       `json:"next,omitempty" required:"false" doc:"the episode after this one; left out at the end"`
	Fonts          []string         `json:"fonts" nullable:"false" doc:"fonts embedded in the file, for styled subtitles"`
	Source         string           `json:"source,omitempty" required:"false" enum:"library,jellyfin" doc:"where the file comes from: Movie Night's own library or Jellyfin"`
	Qualities      []WatchQuality   `json:"qualities" nullable:"false" doc:"the Quality presets that shrink this file, largest first; empty for a small file"`
	Quality        string           `json:"quality" doc:"the preset this stream is shrunk to; empty: the file's own quality (also when the asked preset would not shrink it)"`
	QualityBusy    bool             `json:"quality_busy,omitempty" required:"false" doc:"a preset was asked for, every transcode slot was taken, and the film plays at its own quality instead"`
}

// WatchReportIn is the player saying where it is.
type WatchReportIn struct {
	_          struct{} `additionalProperties:"true"`
	Ticket     string   `json:"ticket" minLength:"10" maxLength:"2000"`
	Event      string   `json:"event" enum:"start,progress,pause,stop"`
	PositionS  float64  `json:"position_s" minimum:"0" maximum:"1000000"`
	DurationS  float64  `json:"duration_s,omitempty" minimum:"0" maximum:"1000000" doc:"the player's own length, used when the file's is unknown"`
	Paused     bool     `json:"paused,omitempty"`
	Audio      *int     `json:"audio,omitempty" minimum:"0" maximum:"100000" nullable:"true"`
	Subtitle   *int     `json:"subtitle,omitempty" minimum:"0" maximum:"100000" nullable:"true"`
	Transcoded bool     `json:"transcoded,omitempty" doc:"playing Jellyfin's HLS rather than the file"`
}

// WatchReportOut says whether the stop recorded the watch.
type WatchReportOut struct {
	Ok      bool `json:"ok" default:"true" required:"false"`
	Watched bool `json:"watched"`
}
