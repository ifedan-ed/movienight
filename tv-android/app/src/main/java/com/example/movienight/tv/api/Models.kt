package com.example.movienight.tv.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// The Movie Night API's answers the TV reads, by the server's schema names
// (docs/openapi.json). Only the fields the TV uses: the JSON reader ignores
// the rest, so a newer server never breaks an older TV.

@Serializable
data class AppToken(val token: String, val user: String, @SerialName("device_id") val deviceId: Int? = null)

@Serializable
data class PairStart(val code: String, val poll: String, @SerialName("expires_in") val expiresIn: Int, val interval: Int)

@Serializable
data class PairPoll(val status: String, val token: String? = null, val user: String? = null, @SerialName("device_id") val deviceId: Int? = null)

@Serializable
data class Profile(
    val id: Int,
    val name: String,
    val avatar: String = "",
    val colour: String = "",
    val active: Boolean = false,
    val kid: Boolean = false,
    val pin: Boolean = false,
    /** A kid's requests: "approval" (they wait for a grown-up) or off. */
    val requests: String = "",
)

/** Whether this profile may request titles: grown-ups, and kids whose
 * requests wait for a grown-up (the website's canRequest). */
fun Profile.canRequest(): Boolean = !kid || requests == "approval"

@Serializable
data class Profiles(val items: List<Profile>, val active: Int = 0)

@Serializable
data class Me(
    val user: String,
    @SerialName("display_name") val displayName: String? = null,
    val profile: Profile,
    @SerialName("profile_count") val profileCount: Int = 1,
)

@Serializable
data class Card(
    val key: String,
    @SerialName("media_type") val mediaType: String,
    @SerialName("tmdb_id") val tmdbId: Int,
    val title: String,
    val year: Int? = null,
    val poster: String? = null,
    val backdrop: String? = null,
    val overview: String? = null,
    val vote: Double? = null,
    val genres: List<String>? = null,
    @SerialName("in_library") val inLibrary: Boolean = false,
    @SerialName("hero_label") val heroLabel: String? = null,
)

/** A Continue watching / Up next card. */
@Serializable
data class UpNext(
    val key: String? = null,
    val title: String = "",
    val subtitle: String? = null,
    @SerialName("media_type") val mediaType: String? = null,
    @SerialName("tmdb_id") val tmdbId: Int? = null,
    val season: Int? = null,
    val episode: Int? = null,
    val backdrop: String? = null,
    val still: String? = null,
    @SerialName("image_item") val imageItem: String? = null,
    @SerialName("series_item") val seriesItem: String? = null,
    val progress: Int = 0,
    val playable: Boolean = true,
    @SerialName("runtime_min") val runtimeMin: Int? = null,
)

@Serializable
data class HomeRowSpec(val key: String, val title: String, val style: String = "poster")

@Serializable
data class HomeSpec(val rows: List<HomeRowSpec>)

/** One row of a Home row group: posters, or wide Continue watching cards
 * (the server sends both kinds in one list, told apart by `style`). */
sealed interface Row {
    val id: String
    val title: String
}

/** A row of posters. [more]: the server has more than the row shows (its
 * See all); [listId]: the row is one of the person's lists. */
data class PosterRow(
    override val id: String,
    override val title: String,
    val items: List<Card>,
    val more: RowMore? = null,
    val listId: Int? = null,
) : Row

/** Where a row's See all goes: the row key the browse grid pages through
 * (GET /api/v1/browse?key=), and the grid's name. */
@Serializable
data class RowMore(val key: String, val title: String = "")
data class WideRow(override val id: String, override val title: String, val items: List<UpNext>) : Row

@Serializable
data class Cards(val items: List<Card>)

/** One page of cards: discover, a collection (watchlist, favorites,
 * ratings), a list, the person's requests. */
@Serializable
data class Page(val items: List<Card>, val more: Boolean = false)

/** One of the person's lists and whether a title is in it (GET .../title/{m}/{id}/lists). */
@Serializable
data class ListMembership(val id: Int, val name: String, @SerialName("in_list") val inList: Boolean = false, val source: String = "")

@Serializable
data class ListsForTitle(val lists: List<ListMembership> = emptyList())

@Serializable
data class ListIn(val name: String)

@Serializable
data class Created(val id: Int)

@Serializable
data class ListItemIn(@SerialName("media_type") val mediaType: String, @SerialName("tmdb_id") val tmdbId: Int)

@Serializable
data class Resume(
    @SerialName("position_s") val positionS: Int,
    @SerialName("duration_s") val durationS: Int? = null,
    val percent: Int? = null,
    val season: Int? = null,
    val episode: Int? = null,
)

@Serializable
data class Season(val number: Int, val name: String? = null, val episodes: Int? = null,
    /** The season's own request status (pending, processing, partial, available), none when nothing is asked for. */
    val status: String? = null)

@Serializable
data class TitleState(
    @SerialName("in_library") val inLibrary: Boolean = false,
    val watchlist: Boolean = false,
    val favorite: Boolean = false,
    val request: String? = null,
)

@Serializable
data class TitleDetail(
    val key: String,
    @SerialName("media_type") val mediaType: String,
    @SerialName("tmdb_id") val tmdbId: Int,
    val title: String,
    val year: Int? = null,
    val overview: String? = null,
    val backdrop: String? = null,
    val poster: String? = null,
    val runtime: Int? = null,
    val certification: String? = null,
    val vote: Double? = null,
    val genres: List<String> = emptyList(),
    @SerialName("number_of_seasons") val seasonCount: Int? = null,
    val seasons: List<Season> = emptyList(),
    val resume: Resume? = null,
    val state: TitleState = TitleState(),
)

@Serializable
data class NextEpisode(val season: Int, val episode: Int)

@Serializable
data class NextEpisodeOut(val next: NextEpisode? = null)

@Serializable
data class Episode(
    val number: Int,
    val name: String,
    val overview: String? = null,
    val still: String? = null,
    val runtime: Int? = null,
    val aired: Boolean = true,
    @SerialName("air_date") val airDate: String? = null,
    @SerialName("in_library") val inLibrary: Boolean = false,
    val watched: Int = 0,
    /** Asked for: pending, processing, available, approval (a kid's ask waiting for a grown-up), or null. */
    val request: String? = null,
)

@Serializable
data class SeasonOut(
    val number: Int,
    val episodes: List<Episode>,
    /** Sonarr is set up and this profile may ask (a kid whose requests are off may not). */
    @SerialName("can_request") val canRequest: Boolean = false,
)

/** A show's request (POST .../request): seasons, single episodes, or neither for the whole show. */
@Serializable
data class ShowRequestIn(val seasons: List<Int>? = null, val episodes: List<EpisodeMark>? = null)

@Serializable
data class EpisodeMark(val season: Int, val episode: Int)

@Serializable
data class EpisodeRequestState(val season: Int, val episode: Int, val request: String? = null)

@Serializable
data class Related(val recommendations: List<Card> = emptyList())

/** Search's answer. [ai]: the words look like a described plot (the
 * server's rule, the phone's too), so the AI's best guess is worth asking. */
@Serializable
data class SearchOut(val library: List<Card> = emptyList(), val tmdb: List<Card> = emptyList(), val ai: Boolean = false)

/** One of the AI's guesses (GET /api/v1/search/ai): the title and a few words on why. */
@Serializable
data class AiGuess(val card: Card, val why: String = "")

/** The AI's best guess. No matches: [note] says why ("the AI had no guess"). */
@Serializable
data class AiGuessOut(val enabled: Boolean = false, val matches: List<AiGuess> = emptyList(), val note: String? = null)

/** One of the lists the person can see. [count]: its titles, unknown
 * (null) for a smart list, whose titles come from its filters. */
@Serializable
data class ListSummary(val id: Int, val name: String, val group: String = "", val starred: Boolean = false, val pinned: Boolean = false,
    val count: Int? = null)

/** The watchlist's, favourites' or ratings' tile on the Lists tab: how many titles. */
@Serializable
data class CollectionTile(val count: Int = 0)

/** GET /api/v1/lists: every list the person can see, and their three
 * collections' counts (null from a server that doesn't send them). */
@Serializable
data class Lists(
    val lists: List<ListSummary> = emptyList(),
    val watchlist: CollectionTile? = null,
    val favorites: CollectionTile? = null,
    val ratings: CollectionTile? = null,
)

@Serializable
data class HistoryItem(
    val card: Card? = null,
    @SerialName("media_type") val mediaType: String,
    val season: Int? = null,
    val episode: Int? = null,
    val ids: List<Int> = emptyList(),
)

@Serializable
data class History(val items: List<HistoryItem> = emptyList(), val more: Boolean = false)

// ---- Playback (POST /api/v1/title/{media}/{id}/watch, /watch/report)

/** What this TV plays without help: the server sends the file as it is
 * when everything in it is listed here, and HLS otherwise (player/Caps.kt). */
@Serializable
data class WatchCaps(
    @SerialName("direct_containers") val directContainers: List<String>,
    @SerialName("direct_video") val directVideo: List<String>,
    @SerialName("direct_audio") val directAudio: List<String>,
    @SerialName("hls_video") val hlsVideo: List<String>,
    @SerialName("hls_audio") val hlsAudio: List<String>,
    @SerialName("audio_channels") val audioChannels: Int? = null,
)

@Serializable
data class WatchIn(
    val caps: WatchCaps,
    val season: Int? = null,
    val episode: Int? = null,
    val audio: Int? = null,
    @SerialName("burn_subtitle") val burnSubtitle: Int? = null,
    val replace: String? = null,
)

@Serializable
data class WatchTrack(
    val index: Int,
    val label: String,
    val codec: String = "",
    val language: String? = null,
    val kind: String? = null,
    val url: String? = null,
    val external: Boolean = false,
    val default: Boolean = false,
    val forced: Boolean = false,
    @SerialName("hearing_impaired") val hearingImpaired: Boolean = false,
    val channels: Int = 0,
)

/** A subtitle found online and kept as a track of the playing file for the
 * whole household (GET/POST /api/v1/title/{media}/{id}/subtitles). */
@Serializable
data class OnlineSubtitle(
    val id: Int,
    val label: String,
    val language: String = "",
    val kind: String = "text",
    val url: String,
    val source: String = "",
    val release: String = "",
    @SerialName("hearing_impaired") val hearingImpaired: Boolean = false,
    @SerialName("delay_s") val delayS: Double = 0.0,
    @SerialName("can_remove") val canRemove: Boolean = false,
)

@Serializable
data class WatchNext(val season: Int, val episode: Int, val title: String)

@Serializable
data class WatchSegment(val kind: String, @SerialName("start_s") val startS: Double, @SerialName("end_s") val endS: Double)

@Serializable
data class WatchChapter(@SerialName("start_s") val startS: Double, val name: String = "")

@Serializable
data class WatchOut(
    val ticket: String,
    val mode: String,
    val url: String,
    val title: String,
    @SerialName("duration_s") val durationS: Double = 0.0,
    @SerialName("resume_s") val resumeS: Double = 0.0,
    val backdrop: String = "",
    val year: Int? = null,
    @SerialName("media_type") val mediaType: String = "",
    val season: Int? = null,
    val episode: Int? = null,
    /** Where the file comes from: "library" (Movie Night's own media
     * service, whose HLS segments carry the file's own timestamps) or
     * "jellyfin". */
    val source: String = "",
    val audio: List<WatchTrack> = emptyList(),
    @SerialName("audio_index") val audioIndex: Int? = null,
    val subtitles: List<WatchTrack> = emptyList(),
    @SerialName("subtitle_index") val subtitleIndex: Int? = null,
    @SerialName("online_subtitles") val onlineSubtitles: List<OnlineSubtitle> = emptyList(),
    @SerialName("subtitle_online_id") val subtitleOnlineId: Int? = null,
    @SerialName("burnt_subtitle") val burntSubtitle: Int? = null,
    /** A subtitle source is set up: the menu offers Download subtitles. */
    @SerialName("subtitle_search") val subtitleSearch: Boolean = false,
    val chapters: List<WatchChapter> = emptyList(),
    val segments: List<WatchSegment> = emptyList(),
    val next: WatchNext? = null,
)

@Serializable
data class WatchReportIn(
    val ticket: String,
    val event: String,
    @SerialName("position_s") val positionS: Double,
    @SerialName("duration_s") val durationS: Double,
    val paused: Boolean,
    val transcoded: Boolean,
    val audio: Int? = null,
    val subtitle: Int? = null,
)

@Serializable
data class WatchReportOut(val watched: Boolean = false)

// ---- Subtitle search (internal/rw/subtitles), as the website's player uses it

@Serializable
data class SubtitleLanguage(val code: String, val name: String)

@Serializable
data class SubtitleLanguages(val enabled: Boolean = false, val default: String = "en", val languages: List<SubtitleLanguage> = emptyList())

@Serializable
data class SubtitleResult(
    val source: String,
    @SerialName("source_label") val sourceLabel: String = "",
    val id: String,
    val language: String = "",
    val release: String = "",
    @SerialName("hearing_impaired") val hearingImpaired: Boolean = false,
    @SerialName("machine_translated") val machine: Boolean = false,
    @SerialName("hash_match") val hashMatch: Boolean = false,
    val downloads: Int = 0,
    val available: Boolean = true,
)

@Serializable
data class SubtitleSearchOut(val results: List<SubtitleResult> = emptyList(), val hidden: Int = 0, val notes: List<String> = emptyList())

@Serializable
data class SubtitleAddIn(val ticket: String, val source: String, val id: String)

@Serializable
data class SubtitleChoiceIn(
    val ticket: String,
    val track: String,
    val language: String = "",
    val forced: Boolean = false,
    @SerialName("hearing_impaired") val hearingImpaired: Boolean = false,
)

@Serializable
data class SubtitleDelayIn(@SerialName("delay_s") val delayS: Double)

@Serializable
data class Ok(val ok: Boolean = true)

@Serializable
data class CastMember(val name: String? = null, val character: String? = null)

/** The title page's fields the player's info screen shows. */
@Serializable
data class TitleInfo(
    val title: String = "",
    val year: Int? = null,
    val overview: String? = null,
    val poster: String? = null,
    val runtime: Int? = null,
    val certification: String? = null,
    val genres: List<String> = emptyList(),
    val directors: List<String> = emptyList(),
    @SerialName("director_label") val directorLabel: String = "",
    val cast: List<CastMember> = emptyList(),
)
