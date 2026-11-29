package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"movienight/server/internal/apierr"
	"movienight/server/internal/auth"
)

// registerAppSignOut adds the route a device (the TV app, the phone app)
// signs itself out with: the token it calls with stops working at once and
// leaves the account's Signed-in devices. Unlike DELETE
// /api/v1/me/devices/{id} it names no device and lists none, so a kid's
// profile may use it too (a kid's TV can be signed out from the TV
// itself; the profile guard keeps /me/devices for grown-ups).
func (a *API) registerAppSignOut() {
	huma.Register(a.huma, huma.Operation{
		OperationID: "app_sign_out_api_v1_app_sign_out_post", Method: http.MethodPost, Path: "/api/v1/app/sign-out",
		Summary: "App Sign Out", Tags: []string{"app"},
		Description: "Signs out the device token this call is made with (any profile, kids' too). 400 for a\n" +
			"browser's sign-in, which signs out at /signout.",
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body Ok }, error) {
		id, err := a.user(ctx)
		if err != nil {
			return nil, err
		}
		if id.Via != auth.ViaApp || id.DeviceID == 0 {
			return nil, apierr.New(http.StatusBadRequest, "Only a device's own token signs out here")
		}
		if _, err := a.Devices.SignOut(ctx, id.AccountID, id.DeviceID); err != nil {
			return nil, a.fail(ctx, err)
		}
		return ok(), nil
	})
}
