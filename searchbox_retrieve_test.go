package mapbox_test

import (
	"context"
	"net/http"
	"testing"

	mapbox "github.com/way-platform/mapbox-go"
)

func TestRetrieve_RequestFormat(t *testing.T) {
	result := mapbox.RetrieveResponse{
		Type: "FeatureCollection",
		Features: []mapbox.RetrieveFeature{
			{
				Type: "Feature",
				Properties: mapbox.RetrieveFeatureProperties{
					MapboxID:    "poi.abc123",
					FeatureType: "poi",
					Name:        "Brandenburger Tor",
					Coordinates: mapbox.RetrieveCoordinates{
						Longitude: 13.3777,
						Latitude:  52.5163,
					},
				},
			},
		},
	}
	var gotReq *http.Request
	client := mapbox.NewClient(mapbox.WithAccessToken("my-token"), mapbox.WithTransport(recordRequest(&gotReq, jsonForTest(t, result))))
	got, err := client.Retrieve(context.Background(), &mapbox.RetrieveRequest{
		MapboxID:     "poi.abc123",
		SessionToken: "test-session-uuid",
	})
	if err != nil {
		t.Fatalf("Retrieve error: %v", err)
	}

	if path := gotReq.URL.Path; path != "/search/searchbox/v1/retrieve/poi.abc123" {
		t.Errorf("path = %q, want %q", path, "/search/searchbox/v1/retrieve/poi.abc123")
	}
	if v := gotReq.URL.Query().Get("session_token"); v != "test-session-uuid" {
		t.Errorf("session_token = %q, want %q", v, "test-session-uuid")
	}
	if v := gotReq.URL.Query().Get("access_token"); v != "my-token" {
		t.Errorf("access_token = %q, want %q", v, "my-token")
	}
	if gotReq.Method != http.MethodGet {
		t.Errorf("Method = %s, want GET", gotReq.Method)
	}

	if len(got.Features) != 1 {
		t.Fatalf("len(Features) = %d, want 1", len(got.Features))
	}
	f := got.Features[0]
	if f.Properties.Coordinates.Longitude != 13.3777 {
		t.Errorf("Longitude = %v, want %v", f.Properties.Coordinates.Longitude, 13.3777)
	}
	if f.Properties.Coordinates.Latitude != 52.5163 {
		t.Errorf("Latitude = %v, want %v", f.Properties.Coordinates.Latitude, 52.5163)
	}
}

// TestRetrieve_Validation checks both sides of each validation rule.
func TestRetrieve_Validation(t *testing.T) {
	for _, tt := range []struct {
		name    string
		req     mapbox.RetrieveRequest
		wantErr bool
	}{
		{name: "missing mapbox_id", req: mapbox.RetrieveRequest{SessionToken: "sess"}, wantErr: true},
		{name: "missing session token", req: mapbox.RetrieveRequest{MapboxID: "poi.123"}, wantErr: true},
		{name: "mapbox_id and session token", req: mapbox.RetrieveRequest{MapboxID: "poi.123", SessionToken: "sess"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got *http.Request
			client := mapbox.NewClient(mapbox.WithAccessToken("t"), mapbox.WithTransport(recordRequest(&got, `{"type": "FeatureCollection", "features": []}`)))
			_, err := client.Retrieve(context.Background(), &tt.req)
			checkValidation(t, err, got != nil, tt.wantErr)
		})
	}
}

func TestRetrieve_HTTPError(t *testing.T) {
	client := mapbox.NewClient(
		mapbox.WithAccessToken("t"),
		mapbox.WithTransport(respond(http.StatusNotFound, `{"message":"Not Found"}`)),
	)
	_, err := client.Retrieve(context.Background(), &mapbox.RetrieveRequest{
		MapboxID:     "poi.nonexistent",
		SessionToken: "sess",
	})
	if err == nil {
		t.Fatal("expected error for 404 response")
	}
	if !mapbox.IsNotFound(err) {
		t.Errorf("IsNotFound(err) = false, want true; err = %v", err)
	}
}
