# Jellyfin and players

Jellyfin is optional. Movie Night plays your own folders itself ([media libraries](self-hosting.md#5-media-libraries)); a Jellyfin server adds its library as a second source, each person's Jellyfin plays, and Jellyfin's own apps (and Infuse or Kodi through it) staying in step with Movie Night. The four `JELLYFIN_*` settings go together: all four or none.

## The library

Set these in `.env` and run `docker compose up -d`:

| Setting | |
|---|---|
| `JELLYFIN_BASE_URL` | Where Movie Night reaches Jellyfin (can be an internal address) |
| `JELLYFIN_PUBLIC_URL` | The Jellyfin address people's browsers use (links to Jellyfin, and the address shown in Profile → Jellyfin) |
| `JELLYFIN_API_KEY` | Jellyfin Dashboard → API Keys |
| `JELLYFIN_USER_ID` | A Jellyfin user who sees every library |

The library syncs when the worker starts, then every 30 minutes, and within a couple of minutes of Radarr or Sonarr importing a file (see [Requests](requests.md)); admins can also press Profile → Rescan Jellyfin library. A read that fails or comes back incomplete changes nothing, and admins see why at the top of Profile.

## Each person's plays

Everyone links their own Jellyfin account once in Profile → Jellyfin (Quick Connect or password; only an encrypted token is kept). From then on:

- their Jellyfin plays are added to their history every 5 minutes. A play marked played in Jellyfin without a date can't go on the timeline, so Profile lists it by name, with "Add to history" (on a day they pick) and "Not watched". Either answer clears it for good,
- ticking an episode in Movie Night marks it played in Jellyfin,
- a title only Jellyfin has plays in Movie Night's own player, streamed through Movie Night.

### Instant plays (optional)

Set a shared secret, `JELLYFIN_WEBHOOK_SECRET`, then either:

- The Movie Night plugin for Jellyfin (plays and progress from any app that plays through Jellyfin): Dashboard → Plugins → Repositories → add `https://<your movie night>/jellyfin/manifest.json`, install Movie Night, restart Jellyfin, and enter your address and the secret in its settings.
- The Webhook plugin: add a Generic destination to `https://<your movie night>/api/v1/scrobble/jellyfin` with the header `X-MovieNight-Token: <secret>`, notification types *PlaybackStop* and *UserDataSaved*, and this template:

    ```json
    {"NotificationType":"{{NotificationType}}","UserId":"{{UserId}}","ItemId":"{{ItemId}}"}
    ```

## Play here

Play here plays the film or episode in the browser, from a media library when one has the file ([self-hosting](self-hosting.md#5-media-libraries)) and from Jellyfin otherwise. This section is about Jellyfin's copy. The browser tells Movie Night which codecs it can decode, and Jellyfin sends the file as it is when the browser can play it. Otherwise Jellyfin remuxes or transcodes it to HLS. Another audio track, or a picture subtitle (PGS, VobSub), restarts the stream from the same second with that track. Text subtitles are shown by the player and never burnt in.

Quality, in the player's settings, offers 1080p at 8 Mbps, 720p at 4 Mbps and 480p at 1.5 Mbps when the file is larger. Movie Night asks Jellyfin for at most that bitrate and that size, and Jellyfin transcodes to fit. The choice is kept in each browser and restarts the stream from the same second. The person's own bitrate limit in Jellyfin still applies.

Every byte goes through Movie Night, so browsers never see a Jellyfin key. Movie Night fetches the media with `JELLYFIN_API_KEY`, limited to the one item a signed stream link names. The link lasts six hours.

The player tells Jellyfin where it is, as the person's own Jellyfin user when they connected their account. A stop past 90 % of the runtime, or into the credits, records the watch and marks it played.

Skip intro and Skip credits appear when Jellyfin has media segments for the item. A segment plugin such as Intro Skipper makes them.

### Subtitles online

The subtitle menu's Search online asks every subtitle site the install has set up at once. The language starts as the one picked in Profile → Subtitles, else English. The subtitle made for this very file comes first, marked Match: OpenSubtitles knows it by the file's hash. Then come the ones whose release name is closest to the file's name, then the most downloaded. Machine-translated ones are left out until asked for.

A picked subtitle shows at once while the film plays on. It stays as a track of that file for everyone in the household. Its delay, set with [ and ] or in the menu, is kept with it, so every device gets the same. The person who added it, or an admin, can remove it.

Podnapisi and Addic7ed (through Gestdown, TV only) need no key. OpenSubtitles, SubDL, SubSource and Jimaku (anime, in Japanese) are used once their keys are set ([configuration](configuration.md#subtitles-online)). These sites hold subtitles their users uploaded, and each has its own terms. OpenSubtitles limits downloads a day. When they are used up, the player says until when.

On a phone, a tap shows or hides the controls. The keys: Space or K plays and pauses, ← and → jump 10 seconds, ↑ and ↓ change the volume, F is fullscreen, M mutes, C changes the subtitles, [ and ] move the subtitles half a second earlier or later, and < and > change the speed.

## Watching in Jellyfin, Infuse or Kodi

Play in Movie Night opens Movie Night's own player. Jellyfin's own apps, and Infuse or Kodi connected to Jellyfin, keep playing by themselves, and the two sides stay in step:

- A play in Jellyfin (or an app connected to it) comes into Movie Night: the resume point through the Movie Night plugin, and the watch, once it is played to the end, through the plugin, the Webhook plugin or the plays sync. Up next and the resume prompt in Movie Night start where you stopped there.
- A play in Movie Night reaches Jellyfin: its resume point follows while you watch (for a title Movie Night plays from its own library, Jellyfin's copy gets the place each time you pause or stop), and a play to the end marks it played. Ticking an episode marks it played too.

## Requests

Requests go to Radarr and Sonarr directly, with or without Jellyfin: see [Requests](requests.md).
