// share_validator.go — encadena tokens de API (#330) y enlaces compartidos de
// solo lectura (#2266) tras el mismo auth.TokenValidator. RequireAuth prueba
// primero el token de API y, si no casa, el enlace compartido vía la interfaz
// opcional auth.ShareBearerValidator.
package httpapi

import (
	"github.com/gnacho/netpulse/server-go/internal/apitoken"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/sharelink"
)

type shareTokenValidator struct {
	api   *apitoken.Store
	share *sharelink.Store
}

func (v *shareTokenValidator) ValidateBearer(raw string) (*auth.User, string) {
	if v.api == nil {
		return nil, ""
	}
	return v.api.ValidateBearer(raw)
}

func (v *shareTokenValidator) ValidateShareBearer(raw string) (*auth.User, string) {
	if v.share == nil {
		return nil, ""
	}
	return v.share.ValidateShareBearer(raw)
}

// ShareGrant delega el alcance del enlace (#2266 fase 2) en el store.
func (v *shareTokenValidator) ShareGrant(linkID string) (kind, id string) {
	if v.share == nil {
		return "", ""
	}
	return v.share.ShareGrant(linkID)
}
