-- 0030: outside scores are filled in the background (internal/scores).
--
-- Until now MDBList's scores (Rotten Tomatoes, Metacritic, Letterboxd,
-- Trakt) were asked for only when someone opened a title's page, so that
-- page waited on MDBList, and showed nothing when MDBList was down for a
-- title nobody had opened before. The worker's scores-fill job now asks
-- for them ahead of time, a batch of titles per request, library titles
-- first.
--
-- mdblist_unknown: MDBList had no entry for the title when it was last
-- asked (fetched_at). Before, such a title was kept as a row of empty
-- scores, indistinguishable from one MDBList knows but has no scores for,
-- and asked again after the usual week. The fill asks an unknown title
-- again only after a much longer interval (scores.UnknownAgain): most are
-- obscure titles MDBList will not learn about soon, and asking each of
-- them every week would spend the daily allowance on nothing. Scores kept
-- from an earlier answer stay (a title MDBList drops keeps what it had).
ALTER TABLE title_extras ADD COLUMN mdblist_unknown boolean NOT NULL DEFAULT false;

-- Rows saved empty before this migration are titles MDBList had nothing
-- for (the title page saved its 404 that way): mark them so. A title
-- MDBList knows but has no score at all for is treated the same, which is
-- what it is worth: nothing to show until MDBList learns more.
UPDATE title_extras SET mdblist_unknown = true
WHERE imdb_rating IS NULL AND imdb_votes IS NULL AND rt_critics IS NULL AND rt_audience IS NULL
  AND rt_url IS NULL AND trakt_rating IS NULL AND trakt_votes IS NULL AND metacritic IS NULL
  AND letterboxd IS NULL AND mdblist_score IS NULL;
