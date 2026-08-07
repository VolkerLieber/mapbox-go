package mapbox_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	mapbox "github.com/way-platform/mapbox-go"
)

func TestGeocode_QueryParams(t *testing.T) {
	var gotReq *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReq = r
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(mapbox.FeatureCollection{Type: "FeatureCollection"}); err != nil {
			t.Errorf("encode response: %v", err)
		}
	}))
	defer srv.Close()

	client := mapbox.NewClient(mapbox.WithAccessToken("my-token"), mapbox.WithBaseURL(srv.URL))
	_, err := client.Geocode(context.Background(), &mapbox.GeocodeRequest{
		Query:     "Aallonmerkki 2, 02320 Espoo, Finland",
		Permanent: true,
		Countries: []string{"fi"},
		Types:     []string{"address"},
		Limit:     1,
		Language:  "fi",
	})
	if err != nil {
		t.Fatalf("Geocode error: %v", err)
	}

	q := gotReq.URL.Query()
	if got := q.Get("q"); got != "Aallonmerkki 2, 02320 Espoo, Finland" {
		t.Errorf("q = %q, want address string", got)
	}
	if got := q.Get("permanent"); got != "true" {
		t.Errorf("permanent = %q, want %q", got, "true")
	}
	if got := q.Get("country"); got != "fi" {
		t.Errorf("country = %q, want %q", got, "fi")
	}
	if got := q.Get("types"); got != "address" {
		t.Errorf("types = %q, want %q", got, "address")
	}
	if got := q.Get("limit"); got != "1" {
		t.Errorf("limit = %q, want %q", got, "1")
	}
	if got := q.Get("language"); got != "fi" {
		t.Errorf("language = %q, want %q", got, "fi")
	}
	if got := q.Get("access_token"); got != "my-token" {
		t.Errorf("access_token = %q, want %q", got, "my-token")
	}
	if gotReq.Method != http.MethodGet {
		t.Errorf("Method = %s, want GET", gotReq.Method)
	}
}

func TestGeocode_ResponseParsing(t *testing.T) {
	const body = `{
		"type": "FeatureCollection",
		"features": [{
			"type": "Feature",
			"geometry": {"type": "Point", "coordinates": [24.7914, 60.1756]},
			"properties": {
				"mapbox_id": "addr.456",
				"feature_type": "address",
				"name": "Aallonmerkki 2",
				"full_address": "Aallonmerkki 2, 02320 Espoo, Finland",
				"context": {
					"address": {
						"mapbox_id": "addr.456",
						"address_number": "2",
						"street_name": "Aallonmerkki"
					},
					"postcode": {"mapbox_id": "post.02320", "name": "02320"},
					"place": {"mapbox_id": "place.espoo", "name": "Espoo"},
					"country": {"mapbox_id": "country.fi", "name": "Finland", "country_code": "FI", "country_code_alpha_3": "FIN"}
				}
			}
		}]
	}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(body)); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	client := mapbox.NewClient(mapbox.WithAccessToken("t"), mapbox.WithBaseURL(srv.URL))
	result, err := client.Geocode(context.Background(), &mapbox.GeocodeRequest{
		Query: "Aallonmerkki 2, Espoo",
	})
	if err != nil {
		t.Fatalf("Geocode error: %v", err)
	}
	if len(result.Features) != 1 {
		t.Fatalf("len(Features) = %d, want 1", len(result.Features))
	}
	f := result.Features[0]
	if f.Geometry.Type != "Point" {
		t.Errorf("Geometry.Type = %q, want Point", f.Geometry.Type)
	}
	if len(f.Geometry.Coordinates) != 2 {
		t.Fatalf("Geometry.Coordinates len = %d, want 2", len(f.Geometry.Coordinates))
	}
	if f.Geometry.Coordinates[0] != 24.7914 {
		t.Errorf("longitude = %f, want 24.7914", f.Geometry.Coordinates[0])
	}
	if f.Geometry.Coordinates[1] != 60.1756 {
		t.Errorf("latitude = %f, want 60.1756", f.Geometry.Coordinates[1])
	}
	if f.Properties.FullAddress != "Aallonmerkki 2, 02320 Espoo, Finland" {
		t.Errorf("FullAddress = %q", f.Properties.FullAddress)
	}
	if f.Properties.Context.Country == nil {
		t.Fatal("expected Country context to be set")
	}
	if f.Properties.Context.Country.CountryCode != "FI" {
		t.Errorf("CountryCode = %q, want FI", f.Properties.Context.Country.CountryCode)
	}
}

func TestGeocode_EmptyQuery(t *testing.T) {
	client := mapbox.NewClient(mapbox.WithAccessToken("t"))
	_, err := client.Geocode(context.Background(), &mapbox.GeocodeRequest{Query: ""})
	if err == nil {
		t.Fatal("expected error for empty query")
	}
}

func TestGeocode_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Not Authorized - Invalid Token"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()

	client := mapbox.NewClient(mapbox.WithAccessToken("bad"), mapbox.WithBaseURL(srv.URL))
	_, err := client.Geocode(context.Background(), &mapbox.GeocodeRequest{Query: "Helsinki"})
	if err == nil {
		t.Fatal("expected error for 401 response")
	}
	if !mapbox.IsUnauthorized(err) {
		t.Errorf("IsUnauthorized(err) = false, want true; err = %v", err)
	}
}

func TestGeocode_AutocompleteFalse(t *testing.T) {
	var gotParam string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotParam = r.URL.Query().Get("autocomplete")
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(mapbox.FeatureCollection{Type: "FeatureCollection"}); err != nil {
			t.Errorf("encode response: %v", err)
		}
	}))
	defer srv.Close()

	ac := false
	client := mapbox.NewClient(mapbox.WithAccessToken("t"), mapbox.WithBaseURL(srv.URL))
	_, err := client.Geocode(context.Background(), &mapbox.GeocodeRequest{
		Query:        "Helsinki",
		Autocomplete: &ac,
	})
	if err != nil {
		t.Fatalf("Geocode error: %v", err)
	}
	if gotParam != "false" {
		t.Errorf("autocomplete = %q, want %q", gotParam, "false")
	}
}
