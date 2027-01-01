package http

import (
	nethttp "net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/lumen"
)

type fakeHostNodes struct{ got []lumen.FoundNode }

func (f *fakeHostNodes) Replace(nodes []lumen.FoundNode) { f.got = nodes }

func TestHostNodes(t *testing.T) {
	put := func(nodes HostNodes, body string) error {
		r := httptest.NewRequest(nethttp.MethodPut, "/internal/v1/lumi/nodes", strings.NewReader(body))
		out, err := HostRoutes(nodes)[0].Handle(&httpapi.Call{R: r})
		if out != nil {
			t.Errorf("answered %v", out)
		}
		return err
	}
	f := &fakeHostNodes{}
	if err := put(f, `{"nodes":[{"name":"attic","address":"192.168.1.9:50051","txt":{"v":"2"}}]}`); err != nil {
		t.Fatal(err)
	}
	if want := []lumen.FoundNode{{Name: "attic", Address: "192.168.1.9:50051", Txt: map[string]string{"v": "2"}}}; !reflect.DeepEqual(f.got, want) {
		t.Fatalf("nodes = %+v", f.got)
	}
	// No node is a report; no list is a mistake.
	if err := put(f, `{"nodes":[]}`); err != nil || len(f.got) != 0 {
		t.Fatalf("an empty report: %v, %+v", err, f.got)
	}
	for _, body := range []string{`{}`, `{"nodes":null}`, `{"nodes":[{"ip":"x"}]}`, `[]`} {
		if err := put(&fakeHostNodes{}, body); err == nil {
			t.Errorf("%s was taken", body)
		}
	}
}
