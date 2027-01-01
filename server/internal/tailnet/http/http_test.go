package http

import (
	"encoding/json"
	"testing"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/tailnet"
)

type fixed tailnet.Status

func (f fixed) Status() tailnet.Status { return tailnet.Status(f) }

func TestTheOperationIsTheContracts(t *testing.T) {
	httpapitest.Fragment(t, func(api *httpapi.API) { Register(api, fixed{}) })
}

func TestStatusOnTheWire(t *testing.T) {
	for want, s := range map[string]tailnet.Status{
		`{"state":"off"}`: {State: tailnet.Off},
		`{"state":"needs_sign_in","sign_in_url":"https://l/a/1"}`: {State: tailnet.NeedsSignIn, SignInURL: "https://l/a/1"},
		`{"state":"on","url":"https://lumilio.x.ts.net"}`:         {State: tailnet.On, URL: "https://lumilio.x.ts.net"},
	} {
		if got, err := json.Marshal(statusDTO(s)); err != nil || string(got) != want {
			t.Errorf("%s, want %s (%v)", got, want, err)
		}
	}
}
