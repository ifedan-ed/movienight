package clients

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"strings"
)

// TMDBImagesURL is where TMDB serves its pictures, one folder per size
// (https://developer.themoviedb.org/docs/image-basics).
const TMDBImagesURL = "https://image.tmdb.org/t/p"

// TMDBImages fetches TMDB's pictures for Movie Night's own picture store
// (internal/images). It is a client of its own rather than a method of
// TMDB: another host, no key, and it runs on the image connection pool
// (Images) so a page of posters being fetched cannot use up the
// connections the API's TMDB calls need.
type TMDBImages struct {
	http *http.Client
	base string
}

// NewTMDBImages makes the client. base is TMDBImagesURL outside tests.
func NewTMDBImages(c *http.Client, base string) *TMDBImages {
	return &TMDBImages{http: c, base: strings.TrimRight(base, "/")}
}

// Picture is one picture's bytes and its media type; nil body (and no
// error) when TMDB has no such picture. size and name are checked by the
// caller (images.Valid): this client only fetches.
//
// Anything but a 200 with an image is an error: TMDB's CDN answers errors
// with an HTML page, which must never be saved as a poster.
func (t *TMDBImages) Picture(ctx context.Context, size, name string) ([]byte, string, error) {
	req, err := http.NewRequest(http.MethodGet, t.base+"/"+size+"/"+name, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := do(ctx, t.http, req, 0, maxImage)
	if err != nil {
		return nil, "", &TMDBError{Status: http.StatusBadGateway, Msg: "the picture didn't arrive (" + err.Error() + ")"}
	}
	if resp.Status == http.StatusNotFound {
		return nil, "", nil
	}
	if resp.Status != http.StatusOK {
		return nil, "", &TMDBError{Status: resp.Status, Msg: fmt.Sprintf("picture answered HTTP %d", resp.Status)}
	}
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(ct, "image/") || len(resp.Body) == 0 {
		return nil, "", &TMDBError{Status: http.StatusBadGateway, Msg: fmt.Sprintf("picture answered %q, not an image", ct)}
	}
	return resp.Body, ct, nil
}
