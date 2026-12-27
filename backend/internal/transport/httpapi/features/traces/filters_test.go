package traces

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/query"
)

func TestParseFilterReadsStatusAndAttributes(t *testing.T) {
	path := "/api/v1/traces?status=ok&attribute=http.route%3D%2Fcheckout&attribute=" + url.QueryEscape("query=a=b")
	filter, _, err := parseFilter(httptest.NewRequest(http.MethodGet, path, nil))
	want := []query.Attribute{{Key: "http.route", Value: "/checkout"}, {Key: "query", Value: "a=b"}}
	if err != nil || filter.Status != query.TraceStatusOK || !reflect.DeepEqual(filter.Attributes, want) {
		t.Fatalf("filter = %+v, %v; want status OK and attributes %+v", filter, err, want)
	}
}

func TestParseFilterRejectsStatusesAndAttributesItCannotMatch(t *testing.T) {
	tooMany := strings.Repeat("&attribute=k%3Dv", maxAttributes+1)
	for _, raw := range []string{"status=UNSET", "attribute=route", "attribute=%3Dvalue", "attribute=key%3D", tooMany,
		"attribute=" + strings.Repeat("k", maxAttributeLength+1) + "%3Dv"} {
		if _, _, err := parseFilter(httptest.NewRequest(http.MethodGet, "/api/v1/traces?"+raw, nil)); err == nil {
			t.Errorf("%.60s: want an error", raw)
		}
	}
}
