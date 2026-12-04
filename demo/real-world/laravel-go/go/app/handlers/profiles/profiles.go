// Package profiles is the port of ProfileController.
package profiles

import (
	"go.laravel.com/web"

	"app/conduit"
)

// Show is getProfile.
func Show(r *web.Request) *web.Response {
	username := r.PathValue("username")
	p, err := conduit.ProfileByUsername(r, username, conduit.UserID(r))
	switch {
	case err != nil:
		return conduit.ServerError()
	case p == nil:
		return conduit.Message(404, "Profile of "+username+" could not be found.")
	}
	return conduit.JSON(200, struct {
		Profile *conduit.Profile `json:"profile"`
	}{p})
}
