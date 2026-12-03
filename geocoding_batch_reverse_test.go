package mapbox_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	mapbox "github.com/way-platform/mapbox-go"
)

func TestBatchReverseGeocode_JSONBody(t *testing.T) {
	var gotReq *http.Request
	body := `{"batch": [{"type": "FeatureCollection", "features": []}, {"type": "FeatureCollection", "features": []}]}`
	client := mapbox.NewClient(mapbox.WithAccessToken("batch-token"), mapbox.WithTransport(recordRequest(&gotReq, body)))
	results, err := client.BatchReverseGeocode(context.Background(), &mapbox.BatchReverseGeocodeRequest{
		Queries: []mapbox.ReverseGeocodeQuery{
			{Longitude: 13.4, Latitude: 52.5},
			{Longitude: -0.12, Latitude: 51.5},
		},
	})
	if err != nil {
		t.Fatalf("BatchReverseGeocode error: %v", err)
	}
	if len(results) != 2 {
		t.Errorf("len(results) = %d, want 2", len(results))
	}
	if ct := gotReq.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if tok := gotReq.URL.Query().Get("access_token"); tok != "batch-token" {
		t.Errorf("access_token = %q in URL", tok)
	}

	// Verify request body format.
	var gotBody []map[string]any
	if err := json.Unmarshal([]byte(readBody(t, gotReq)), &gotBody); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	if len(gotBody) != 2 {
		t.Fatalf("len(body) = %d, want 2", len(gotBody))
	}
	for i, q := range gotBody {
		if types, ok := q["types"].(string); !ok || types != "address" {
			t.Errorf("query[%d].types = %v, want \"address\"", i, q["types"])
		}
	}
	if gotBody[0]["longitude"] != 13.4 {
		t.Errorf("query[0].longitude = %v, want 13.4", gotBody[0]["longitude"])
	}
}

func TestBatchReverseGeocode_PermanentParam(t *testing.T) {
	tests := []struct {
		name      string
		permanent bool
		wantParam string
	}{
		{"temporary omits param", false, ""},
		{"permanent sets param", true, "true"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotReq *http.Request
			client := mapbox.NewClient(mapbox.WithAccessToken("t"), mapbox.WithTransport(recordRequest(&gotReq, `{"batch": [{"type": "FeatureCollection", "features": []}]}`)))
			_, err := client.BatchReverseGeocode(context.Background(), &mapbox.BatchReverseGeocodeRequest{
				Queries:   []mapbox.ReverseGeocodeQuery{{Longitude: 13.4, Latitude: 52.5}},
				Permanent: tc.permanent,
			})
			if err != nil {
				t.Fatalf("BatchReverseGeocode error: %v", err)
			}
			if got := gotReq.URL.Query().Get("permanent"); got != tc.wantParam {
				t.Errorf("permanent param = %q, want %q", got, tc.wantParam)
			}
			// permanent must not appear in the JSON body - it's a query param only
			var gotBody []map[string]any
			if err := json.Unmarshal([]byte(readBody(t, gotReq)), &gotBody); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if len(gotBody) > 0 {
				if _, ok := gotBody[0]["permanent"]; ok {
					t.Errorf("permanent field must not appear in request body")
				}
			}
		})
	}
}

// TestBatchReverseGeocode_Validation checks both sides of each validation rule.
func TestBatchReverseGeocode_Validation(t *testing.T) {
	for _, tt := range []struct {
		name    string
		queries int
		wantErr bool
	}{
		{name: "0 queries", queries: 0, wantErr: true},
		{name: "1 query", queries: 1},
		{name: "1000 queries", queries: 1000},
		{name: "1001 queries", queries: 1001, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got *http.Request
			client := mapbox.NewClient(mapbox.WithAccessToken("t"), mapbox.WithTransport(recordRequest(&got, `{"batch": []}`)))
			_, err := client.BatchReverseGeocode(context.Background(), &mapbox.BatchReverseGeocodeRequest{
				Queries: make([]mapbox.ReverseGeocodeQuery, tt.queries),
			})
			checkValidation(t, err, got != nil, tt.wantErr)
		})
	}
}
