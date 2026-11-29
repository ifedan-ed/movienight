# Profiles

One sign-in can hold several people. Each is a profile with its own history, resume points, watchlist, favourites, ratings, lists, Home rows, recommendations, and player and subtitle settings. A household can share one account and still keep everyone's watching apart, and anyone who wants their own sign-in can still have one.

The account's own profile is the first one. Add the others in Profile → Profiles.

## Who's watching?

After signing in on the website, an account with more than one profile shows "Who's watching?". Pick a profile and the site is that person's until someone switches. The picker shows again on each new visit, and Profile → Switch profile opens it at any time.

The profile picked is kept with that browser's sign-in on the server, so it stays picked after a reload and each browser or phone can be on a different profile.

The iPhone, Android and Android TV apps show the same picker each time they start, and after signing in, on an account with more than one profile; Profile → Switch profile opens it at any time. A phone or TV with changes it hasn't sent yet (offline) switches once they are sent, so they stay with the profile that made them.

## What each profile keeps, and what is shared

Each profile has its own:

- history and what it has started watching,
- watchlist, favourites, ratings and comments, liked and rated episodes,
- lists,
- Home rows, "Because you watched" and "Picked for you",
- player, subtitle language and subtitle mode, and the subtitle picked for each title,
- time zone, digest emails (a grown-up's profile can set its own address in Profile → Emails),
- Jellyfin account, if it connects one in Profile → Jellyfin while on that profile, and Kodi token.

Shared by the whole account: the password or OIDC sign-in, the signed-in phones and TVs, and the account page. Each profile's requests are kept as its own, under Profile → Requests.

Other people on the install see a profile's ratings and comments under the profile's name, as they see anyone's.

## Kids' profiles

A kid's profile has an age limit: all ages, 7, 10, 13 or 16. Titles rated above it are not shown anywhere: Home, Discover, search, people, lists, recommendations and requests. Opening one by its address says it isn't available, and it can't be played, in the browser or in another player.

The rating is the one TMDB lists for your `WATCH_REGION`, else the United States one, read as the age it is meant for (US PG as 8, PG-13 as 13, TV-14 as 14, R and TV-MA as 17, UK 12A as 12, German FSK 16 as 16, and so on). A title with no rating, or a rating Movie Night doesn't know, is not shown to a kid. Each title's rating is read once, the first time a kid's profile meets it, and kept.

Requests on a kid's profile are either off, or "Ask a grown-up": the request (a film, a show, seasons or single episodes) waits under Profile → Profiles → Requests to approve, where a grown-up approves it (it goes to Radarr or Sonarr, kept as the kid's request with who approved it) or declines it.

A kid's profile has no settings (but which notifications the iPhone app gets on it), no account page, no signed-in devices and no profile management. It is never an admin, even on an admin's account.

## PINs

Any profile can have a 4-digit PIN. Switching to it asks for the PIN; that includes leaving a kid's profile for a grown-up's. A kid's profile can have one too, so siblings stay out of each other's.

Wrong PINs are counted per profile, whichever browser or phone they came from: 4 are free, then waits of 1, 5 and 15 minutes, an hour and 4 hours, and the 10th closes that PIN for a day. Setting a new PIN clears the count, and signing out and in again always lands on the account's own profile. PINs are stored as scrypt hashes, as passwords are.

A grown-up's profile without a PIN can be picked by anyone at the picker. If a kid shares the device, give the grown-ups' profiles a PIN.

## Managing profiles

Profile → Profiles, from any profile but a kid's:

- Add a profile: a name, one of the drawn avatars or the name's first letter, and a colour.
- Make it a kid's, and set the age limit and requests.
- Set, change or remove a PIN.
- Delete a profile. Its history, ratings, watchlist, lists and settings are deleted with it, and any browser or phone that was on it is signed out. The account's own profile can't be deleted, nor the profile in use.

## Phones and TVs

A phone that signs in through the website starts on the profile that browser is on. A phone or TV signed in with the account's username and password starts on the account's own profile. A TV signed in with a code starts on the profile of whoever entered the code. Either way "Who's watching?" follows when the account has more than one. A Kodi paired in Profile → Kodi and other players reports the watches of the profile it was paired from.

## For the person running it

Profiles came with migration `0026_profiles.sql`, which runs by itself on the next start. There is nothing to set. Back up first as for any update ([Backups and upgrades](operations.md)).

- `admin user list` lists each profile under its account, as `profile of NAME`, with `kid` for kids. A profile has no sign-in of its own: the admin commands refuse its name and ask for the account's.
- Admin rights follow the account: a grown-up's profile of an admin's account is an admin, a kid's never is.
- With OIDC, the account's own profile takes its name from the provider at each sign-in, as before; the other profiles keep the names given them.
- Deleting an account's `users` row deletes its profiles and all of their data too.

## The API, for apps

The phone and TV apps use these routes for the picker. The active profile is kept on the server with the sign-in (the browser's session, or the device token), so after a select every later request runs as that profile: nothing extra is sent with each request, and no header or token claim can name a profile.

| Route | What it does |
|---|---|
| `GET /api/v1/me` | `profile` is the profile in use; `profile_count` how many the account has. Show the picker after sign-in when it is more than 1 |
| `GET /api/v1/profiles` | The account's profiles (`id`, `name`, `avatar`, `colour`, `kid`, `max_age`, `requests`, `pin`, `owner`, `active`), `active`, `can_manage`, and the `avatars`, `colours` and `age_limits` a profile can take |
| `POST /api/v1/profiles/{id}/select` | Body `{"pin": "1234"}` (empty when it has none). 200 with the profile; 403 "Wrong PIN"; 429 "Too many tries. Wait N minutes." once the wrong PINs earn a wait |
| `POST /api/v1/profiles`, `PATCH /api/v1/profiles/{id}` | Add or change a profile: `name`, `avatar`, `colour`, `kid`, `max_age`, `requests` (`off` or `approval`) |
| `PUT /api/v1/profiles/{id}/pin`, `DELETE /api/v1/profiles/{id}/pin` | Set (`{"pin": "1234"}`) or remove a PIN |
| `DELETE /api/v1/profiles/{id}` | Delete a profile and its data |
| `GET /api/v1/approvals`, `POST /api/v1/approvals/{id}` | Kids' requests waiting, and `{"approve": true}` or `false` |

Everything but the picker's two routes answers 403 on a kid's profile. A title above a kid's limit answers 403 "Not available on this profile" on every `/api/v1/title/{media}/{id}/...` route, Play and the player included. A kid's request that waits for a grown-up comes back with the title's `state.request` set to `approval`.

`avatar` is a name (`smile`, `cat`, `bear`, `fox`, `robot`, `rocket`, `star`, `ghost`, or `""` for the name's first letter) and `colour` one of eight names. The website draws them in `web/static/js/avatars.js`; an app draws its own to match.
