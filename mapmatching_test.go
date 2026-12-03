package mapbox_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	mapbox "github.com/way-platform/mapbox-go"
)

func TestMapMatch_FormBody(t *testing.T) {
	var gotReq *http.Request
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReq = r
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(mapbox.MapMatchResponse{Code: mapbox.CodeOK}); err != nil {
			t.Errorf("encode response: %v", err)
		}
	}))
	defer srv.Close()

	client := mapbox.NewClient(
		mapbox.WithAccessToken("test-token"),
		mapbox.WithBaseURL(srv.URL),
	)
	_, err := client.MapMatch(context.Background(), &mapbox.MapMatchRequest{
		Coordinates: []mapbox.Coordinate{
			{Longitude: 13.4, Latitude: 52.5},
			{Longitude: 13.5, Latitude: 52.6},
		},
	})
	if err != nil {
		t.Fatalf("MapMatch error: %v", err)
	}

	// Verify HTTP method and content-type.
	if gotReq.Method != http.MethodPost {
		t.Errorf("Method = %s, want POST", gotReq.Method)
	}
	if ct := gotReq.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type = %q, want application/x-www-form-urlencoded", ct)
	}

	// Verify access_token is in the URL query, not the body.
	if tok := gotReq.URL.Query().Get("access_token"); tok != "test-token" {
		t.Errorf("access_token = %q, want %q", tok, "test-token")
	}
	if strings.Contains(gotBody, "access_token") {
		t.Error("access_token must not appear in the form body")
	}

	// Verify form body fields.
	form, err := url.ParseQuery(gotBody)
	if err != nil {
		t.Fatalf("parse form body: %v", err)
	}
	if coords := form.Get("coordinates"); coords != "13.4,52.5;13.5,52.6" {
		t.Errorf("coordinates = %q, want %q", coords, "13.4,52.5;13.5,52.6")
	}
	if form.Get("tidy") != "true" {
		t.Errorf("tidy = %q, want %q", form.Get("tidy"), "true")
	}
	if form.Get("geometries") != "geojson" {
		t.Errorf("geometries = %q, want %q", form.Get("geometries"), "geojson")
	}
	if form.Get("overview") != "full" {
		t.Errorf("overview = %q, want %q", form.Get("overview"), "full")
	}
	if form.Get("annotations") != "duration" {
		t.Errorf("annotations = %q, want %q", form.Get("annotations"), "duration")
	}
}

func TestMapMatch_RadiusesAndTimestamps(t *testing.T) {
	_, form := mapMatchRequestForTest(t, &mapbox.MapMatchRequest{
		Coordinates: []mapbox.Coordinate{
			{Longitude: 1.0, Latitude: 2.0},
			{Longitude: 3.0, Latitude: 4.0},
		},
		Radiuses:   []float64{25.0, 25.0},
		Timestamps: []float64{1700000000.0, 1700000010.0},
	})
	if r := form.Get("radiuses"); r != "25;25" {
		t.Errorf("radiuses = %q, want %q", r, "25;25")
	}
	if ts := form.Get("timestamps"); ts != "1700000000;1700000010" {
		t.Errorf("timestamps = %q, want %q", ts, "1700000000;1700000010")
	}
}

func TestMapMatch_NoMatch_NotAnError(t *testing.T) {
	resp := mapMatchResponseForTest(t, jsonForTest(t, mapbox.MapMatchResponse{
		Code:    mapbox.CodeNoMatch,
		Message: "Could not match the trace",
	}))
	if resp.Code != mapbox.CodeNoMatch {
		t.Errorf("Code = %q, want %q", resp.Code, mapbox.CodeNoMatch)
	}
	if resp.Code.IsSuccess() {
		t.Error("NoMatch.IsSuccess() = true, want false")
	}
}

func TestMapMatch_HTTPError(t *testing.T) {
	client := mapbox.NewClient(
		mapbox.WithAccessToken("t"),
		mapbox.WithTransport(respond(http.StatusUnprocessableEntity, `{"code":"InvalidInput","message":"bad request"}`)),
	)
	_, err := client.MapMatch(context.Background(), &mapbox.MapMatchRequest{
		Coordinates: []mapbox.Coordinate{{1, 2}, {3, 4}},
	})
	if err == nil {
		t.Fatal("expected error for 422 response")
	}
	if !mapbox.IsInvalidInput(err) {
		t.Errorf("IsInvalidInput(err) = false, want true; err = %v", err)
	}
}

func TestMapMatch_WithTransport_CalledOnEveryRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(mapbox.MapMatchResponse{Code: mapbox.CodeOK}); err != nil {
			t.Errorf("encode response: %v", err)
		}
	}))
	defer srv.Close()

	var transportCalls int
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		transportCalls++
		// Verify access_token was injected before reaching the transport.
		if tok := req.URL.Query().Get("access_token"); tok != "my-token" {
			t.Errorf("WithTransport: expected access_token %q in URL, got %q", "my-token", tok)
		}
		return http.DefaultTransport.RoundTrip(req)
	})

	client := mapbox.NewClient(
		mapbox.WithAccessToken("my-token"),
		mapbox.WithBaseURL(srv.URL),
		mapbox.WithTransport(rt),
	)

	for range 3 {
		_, _ = client.MapMatch(context.Background(), &mapbox.MapMatchRequest{
			Coordinates: []mapbox.Coordinate{{1, 2}, {3, 4}},
		})
	}
	if transportCalls != 3 {
		t.Errorf("expected WithTransport called 3 times, got %d", transportCalls)
	}
}

func TestMapMatch_Retry_On500(t *testing.T) {
	attempts := 0
	rt := roundTripFunc(func(*http.Request) (*http.Response, error) {
		attempts++
		if attempts < 3 {
			return newResponse(http.StatusInternalServerError, "server error"), nil
		}
		return newResponse(http.StatusOK, jsonForTest(t, mapbox.MapMatchResponse{Code: mapbox.CodeOK})), nil
	})

	noopSleep := func(_ context.Context, _ time.Duration) bool { return true }
	client := mapbox.NewClient(
		mapbox.WithAccessToken("t"),
		mapbox.WithTransport(rt),
		mapbox.WithRetryCount(3),
		mapbox.WithRetrySleepForTest(noopSleep),
	)
	resp, err := client.MapMatch(context.Background(), &mapbox.MapMatchRequest{
		Coordinates: []mapbox.Coordinate{{1, 2}, {3, 4}},
	})
	if err != nil {
		t.Fatalf("expected success after retries, got %v", err)
	}
	if !resp.Code.IsSuccess() {
		t.Errorf("expected Ok code, got %q", resp.Code)
	}
	if attempts != 3 {
		t.Errorf("expected 3 attempts, got %d", attempts)
	}
}

func TestMapMatch_NoRetry_On400(t *testing.T) {
	attempts := 0
	rt := roundTripFunc(func(*http.Request) (*http.Response, error) {
		attempts++
		return newResponse(http.StatusBadRequest, "bad request"), nil
	})

	noopSleep := func(_ context.Context, _ time.Duration) bool { return true }
	client := mapbox.NewClient(
		mapbox.WithAccessToken("t"),
		mapbox.WithTransport(rt),
		mapbox.WithRetryCount(3),
		mapbox.WithRetrySleepForTest(noopSleep),
	)
	_, err := client.MapMatch(context.Background(), &mapbox.MapMatchRequest{
		Coordinates: []mapbox.Coordinate{{1, 2}, {3, 4}},
	})
	if err == nil {
		t.Fatal("expected error for 400 response")
	}
	if attempts != 1 {
		t.Errorf("expected exactly 1 attempt (no retry on 400), got %d", attempts)
	}
}

// TestMapMatch_Validation checks both sides of each validation rule: invalid
// requests fail without being sent, valid ones are sent and succeed.
func TestMapMatch_Validation(t *testing.T) {
	coords := []mapbox.Coordinate{{1, 2}, {3, 4}}
	distance := []mapbox.MapMatchAnnotation{mapbox.MapMatchAnnotationDistance}
	for _, tt := range []struct {
		name    string
		req     mapbox.MapMatchRequest
		wantErr bool
	}{
		{name: "1 coordinate", req: mapbox.MapMatchRequest{Coordinates: coords[:1]}, wantErr: true},
		{name: "2 coordinates", req: mapbox.MapMatchRequest{Coordinates: coords}},
		{name: "100 coordinates", req: mapbox.MapMatchRequest{Coordinates: make([]mapbox.Coordinate, 100)}},
		{name: "101 coordinates", req: mapbox.MapMatchRequest{Coordinates: make([]mapbox.Coordinate, 101)}, wantErr: true},
		{name: "radiuses length mismatch", req: mapbox.MapMatchRequest{Coordinates: coords, Radiuses: []float64{5}}, wantErr: true},
		{name: "radiuses length match", req: mapbox.MapMatchRequest{Coordinates: coords, Radiuses: []float64{5, 5}}},
		{name: "timestamps length mismatch", req: mapbox.MapMatchRequest{Coordinates: coords, Timestamps: []float64{1700000000}}, wantErr: true},
		{name: "timestamps length match", req: mapbox.MapMatchRequest{Coordinates: coords, Timestamps: []float64{1700000000, 1700000010}}},
		{name: "language without steps", req: mapbox.MapMatchRequest{Coordinates: coords, Language: "de"}, wantErr: true},
		{name: "language with steps", req: mapbox.MapMatchRequest{Coordinates: coords, Language: "de", Steps: true}},
		{name: "annotations with overview simplified", req: mapbox.MapMatchRequest{Coordinates: coords, Overview: mapbox.MapMatchOverviewSimplified, Annotations: distance}, wantErr: true},
		{name: "annotations with overview false", req: mapbox.MapMatchRequest{Coordinates: coords, Overview: mapbox.MapMatchOverviewFalse, Annotations: distance}, wantErr: true},
		{name: "annotations with overview full", req: mapbox.MapMatchRequest{Coordinates: coords, Overview: mapbox.MapMatchOverviewFull, Annotations: distance}},
		{name: "annotations with default overview", req: mapbox.MapMatchRequest{Coordinates: coords, Annotations: distance}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got *http.Request
			client := mapbox.NewClient(mapbox.WithAccessToken("t"), mapbox.WithTransport(recordRequest(&got, `{"code": "Ok"}`)))
			_, err := client.MapMatch(context.Background(), &tt.req)
			checkValidation(t, err, got != nil, tt.wantErr)
		})
	}
}

func TestMapMatch_GeometryDecoded(t *testing.T) {
	resp := mapMatchResponseForTest(t, `{
		"code": "Ok",
		"matchings": [{
			"confidence": 0.9,
			"geometry": {
				"type": "LineString",
				"coordinates": [[24.846, 60.315], [24.848, 60.316]]
			},
			"distance": 100,
			"duration": 30
		}],
		"tracepoints": []
	}`)
	if len(resp.Matchings) != 1 {
		t.Fatalf("len(Matchings) = %d, want 1", len(resp.Matchings))
	}
	coords := resp.Matchings[0].Geometry.Coordinates
	if len(coords) != 2 {
		t.Fatalf("len(Coordinates) = %d, want 2", len(coords))
	}
	// GeoJSON is [longitude, latitude]
	if coords[0][0] != 24.846 || coords[0][1] != 60.315 {
		t.Errorf("coords[0] = %v, want [24.846 60.315]", coords[0])
	}
	if coords[1][0] != 24.848 || coords[1][1] != 60.316 {
		t.Errorf("coords[1] = %v, want [24.848 60.316]", coords[1])
	}
}

func TestMapMatch_LegsDecoded(t *testing.T) {
	resp := mapMatchResponseForTest(t, `{
		"code": "Ok",
		"matchings": [{
			"confidence": 0.9,
			"geometry": {
				"type": "LineString",
				"coordinates": [[24.846, 60.315], [24.847, 60.3155], [24.848, 60.316]]
			},
			"distance": 200,
			"duration": 60,
			"legs": [
				{"annotation": {"duration": [1.5]}},
				{"annotation": {"duration": [2.0, 3.0]}}
			]
		}],
		"tracepoints": [
			{"location": [24.846, 60.315], "waypoint_index": 0, "matchings_index": 0, "alternatives_count": 0, "name": "A"},
			{"location": [24.847, 60.3155], "waypoint_index": 1, "matchings_index": 0, "alternatives_count": 0, "name": "B"},
			{"location": [24.848, 60.316], "waypoint_index": 2, "matchings_index": 0, "alternatives_count": 0, "name": "C"}
		]
	}`)
	if len(resp.Matchings) != 1 {
		t.Fatalf("len(Matchings) = %d, want 1", len(resp.Matchings))
	}
	legs := resp.Matchings[0].Legs
	if len(legs) != 2 {
		t.Fatalf("len(Legs) = %d, want 2", len(legs))
	}
	if legs[0].Annotation == nil || len(legs[0].Annotation.Duration) != 1 {
		t.Fatalf("leg[0].Annotation.Duration len = %v, want 1", legs[0].Annotation)
	}
	if legs[1].Annotation == nil || len(legs[1].Annotation.Duration) != 2 {
		t.Fatalf("leg[1].Annotation.Duration len = %v, want 2", legs[1].Annotation)
	}
	if legs[1].Annotation.Duration[0] != 2.0 || legs[1].Annotation.Duration[1] != 3.0 {
		t.Errorf("leg[1].Annotation.Duration = %v, want [2.0, 3.0]", legs[1].Annotation.Duration)
	}
}

func TestMapMatch_Options(t *testing.T) {
	for _, tt := range []struct {
		name string
		req  mapbox.MapMatchRequest
		want map[string]string // "" means the parameter must be absent
	}{
		{
			name: "defaults",
			want: map[string]string{"tidy": "true", "overview": "full", "annotations": "duration", "steps": "", "language": ""},
		},
		{
			name: "tidy disabled",
			req:  mapbox.MapMatchRequest{Tidy: new(false)},
			want: map[string]string{"tidy": ""},
		},
		{
			name: "tidy enabled",
			req:  mapbox.MapMatchRequest{Tidy: new(true)},
			want: map[string]string{"tidy": "true"},
		},
		{
			name: "overview simplified omits default annotations",
			req:  mapbox.MapMatchRequest{Overview: mapbox.MapMatchOverviewSimplified},
			want: map[string]string{"overview": "simplified", "annotations": ""},
		},
		{
			name: "overview false omits default annotations",
			req:  mapbox.MapMatchRequest{Overview: mapbox.MapMatchOverviewFalse},
			want: map[string]string{"overview": "false", "annotations": ""},
		},
		{
			name: "annotations",
			req: mapbox.MapMatchRequest{Annotations: []mapbox.MapMatchAnnotation{
				mapbox.MapMatchAnnotationDistance,
				mapbox.MapMatchAnnotationDuration,
				mapbox.MapMatchAnnotationSpeed,
				mapbox.MapMatchAnnotationCongestion,
				mapbox.MapMatchAnnotationCongestionNumeric,
				mapbox.MapMatchAnnotationMaxSpeed,
			}},
			want: map[string]string{"overview": "full", "annotations": "distance,duration,speed,congestion,congestion_numeric,maxspeed"},
		},
		{
			name: "steps with language",
			req:  mapbox.MapMatchRequest{Steps: true, Language: "de"},
			want: map[string]string{"steps": "true", "language": "de"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.req.Coordinates = []mapbox.Coordinate{{1, 2}, {3, 4}}
			_, form := mapMatchRequestForTest(t, &tt.req)
			for key, want := range tt.want {
				if want == "" {
					if form.Has(key) {
						t.Errorf("%s = %q, want absent", key, form.Get(key))
					}
					continue
				}
				if got := form.Get(key); got != want {
					t.Errorf("%s = %q, want %q", key, got, want)
				}
			}
		})
	}
}

func TestMapMatch_Profile(t *testing.T) {
	for _, tt := range []struct {
		profile  mapbox.MapMatchProfile
		wantPath string
	}{
		{profile: "", wantPath: "/matching/v5/mapbox/driving"},
		{profile: mapbox.MapMatchProfileDriving, wantPath: "/matching/v5/mapbox/driving"},
		{profile: mapbox.MapMatchProfileDrivingTraffic, wantPath: "/matching/v5/mapbox/driving-traffic"},
		{profile: mapbox.MapMatchProfileWalking, wantPath: "/matching/v5/mapbox/walking"},
		{profile: mapbox.MapMatchProfileCycling, wantPath: "/matching/v5/mapbox/cycling"},
	} {
		path, _ := mapMatchRequestForTest(t, &mapbox.MapMatchRequest{
			Profile:     tt.profile,
			Coordinates: []mapbox.Coordinate{{1, 2}, {3, 4}},
		})
		if path != tt.wantPath {
			t.Errorf("profile %q: path = %q, want %q", tt.profile, path, tt.wantPath)
		}
	}
}

func TestMapMatch_AnnotationsDecoded(t *testing.T) {
	resp := mapMatchResponseForTest(t, `{
		"code": "Ok",
		"matchings": [{"legs": [{"annotation": {
			"distance": [4.3, 5.1, 6.6],
			"duration": [1, 1.2, 2],
			"speed": [4.3, 4.2, 2.8],
			"congestion": ["low", "moderate", "unknown"],
			"congestion_numeric": [12, 40, null],
			"maxspeed": [{"speed": 48, "unit": "km/h"}, {"unknown": true}, {"none": true}]
		}}]}]
	}`)
	got := resp.Matchings[0].Legs[0].Annotation
	want := &mapbox.LegAnnotation{
		Distance:          []float64{4.3, 5.1, 6.6},
		Duration:          []float64{1, 1.2, 2},
		Speed:             []float64{4.3, 4.2, 2.8},
		Congestion:        []string{"low", "moderate", "unknown"},
		CongestionNumeric: []*float64{new(12.0), new(40.0), nil},
		MaxSpeed:          []mapbox.MaxSpeed{{Speed: 48, Unit: "km/h"}, {Unknown: true}, {None: true}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Annotation =\n%s\nwant\n%s", jsonForTest(t, got), jsonForTest(t, want))
	}
}

func TestMapMatch_StepsDecoded(t *testing.T) {
	resp := mapMatchResponseForTest(t, `{
		"code": "Ok",
		"matchings": [{
			"legs": [{
				"admins": [{"iso_3166_1": "DE", "iso_3166_1_alpha3": "DEU"}],
				"steps": [{
					"maneuver": {
						"type": "roundabout", "modifier": "left", "instruction": "Im Kreisverkehr die 2. Ausfahrt nehmen",
						"location": [13.424671, 52.508812], "bearing_before": 299, "bearing_after": 202, "exit": 2
					},
					"distance": 236.9, "duration": 59.1, "weight": 59.1,
					"geometry": {"type": "LineString", "coordinates": [[13.424671, 52.508812], [13.42, 52.5]]},
					"name": "Adalbertstraße", "ref": "B 96", "destinations": "Mitte", "exits": "3",
					"driving_side": "right", "mode": "driving", "pronunciation": "a", "rotary_name": "Platz", "rotary_pronunciation": "b",
					"speedLimitSign": "vienna", "speedLimitUnit": "km/h",
					"intersections": [{
						"location": [13.424671, 52.508812], "bearings": [120, 210, 300], "entry": [false, true, true],
						"in": 0, "out": 1, "classes": ["toll"], "geometry_index": 0, "duration": 2.5,
						"tunnel_name": "Tiergartentunnel", "mapbox_streets_v8": {"class": "street"}, "is_urban": true, "admin_index": 0,
						"rest_stop": {"type": "rest_area", "name": "Rast"}, "toll_collection": {"type": "toll_gantry"},
						"railway_crossing": true, "traffic_signal": true, "stop_sign": true, "yield_sign": true,
						"lanes": [
							{"valid": true, "active": true, "valid_indication": "straight", "indications": ["left", "straight"], "access": {"designated": ["bus", "taxi"]}},
							{"valid": false, "active": false, "indications": ["right"]}
						]
					}]
				}]
			}]
		}]
	}`)
	wantLeg := mapbox.Leg{
		Admins: []mapbox.Admin{{CountryCode: "DE", CountryCodeAlpha3: "DEU"}},
		Steps: []mapbox.Step{{
			Maneuver: mapbox.Maneuver{
				Type: "roundabout", Modifier: "left", Instruction: "Im Kreisverkehr die 2. Ausfahrt nehmen",
				Location: []float64{13.424671, 52.508812}, BearingBefore: 299, BearingAfter: 202, Exit: new(2),
			},
			Distance: 236.9, Duration: 59.1, Weight: 59.1,
			Geometry: &mapbox.GeoJSONGeometry{Type: "LineString", Coordinates: [][]float64{{13.424671, 52.508812}, {13.42, 52.5}}},
			Name:     "Adalbertstraße", Ref: "B 96", Destinations: "Mitte", Exits: "3",
			DrivingSide: "right", Mode: "driving", Pronunciation: "a", RotaryName: "Platz", RotaryPronunciation: "b",
			SpeedLimitSign: "vienna", SpeedLimitUnit: "km/h",
			Intersections: []mapbox.Intersection{{
				Location: []float64{13.424671, 52.508812}, Bearings: []float64{120, 210, 300}, Entry: []bool{false, true, true},
				In: new(0), Out: new(1), Classes: []string{"toll"}, GeometryIndex: new(0), Duration: 2.5,
				TunnelName: "Tiergartentunnel", MapboxStreetsV8: &mapbox.MapboxStreetsV8{Class: "street"}, IsUrban: new(true), AdminIndex: new(0),
				RestStop: &mapbox.RestStop{Type: "rest_area", Name: "Rast"}, TollCollection: &mapbox.TollCollection{Type: "toll_gantry"},
				RailwayCrossing: true, TrafficSignal: true, StopSign: true, YieldSign: true,
				Lanes: []mapbox.Lane{
					{Valid: true, Active: new(true), ValidIndication: "straight", Indications: []string{"left", "straight"}, Access: &mapbox.LaneAccess{Designated: []string{"bus", "taxi"}}},
					{Active: new(false), Indications: []string{"right"}},
				},
			}},
		}},
	}
	if got := resp.Matchings[0].Legs[0]; !reflect.DeepEqual(got, wantLeg) {
		t.Errorf("Leg =\n%s\nwant\n%s", jsonForTest(t, got), jsonForTest(t, wantLeg))
	}
}

func TestMapMatch_WeightsAndDistancesDecoded(t *testing.T) {
	resp := mapMatchResponseForTest(t, `{
		"code": "Ok",
		"tracepoints": [
			{"location": [-73.985561, 40.757153], "layer": 1, "name": "West 44th Street", "distance": 1.076, "alternatives_count": 0, "waypoint_index": 0, "matchings_index": 0}
		],
		"matchings": [{
			"confidence": 0.98, "distance": 126.467, "duration": 32.522, "weight": 39.211, "weight_name": "auto",
			"legs": [{"summary": "West 44th Street", "distance": 126.467, "duration": 32.522, "weight": 39.211}]
		}]
	}`)
	wantTracepoint := &mapbox.Tracepoint{Location: []float64{-73.985561, 40.757153}, Name: "West 44th Street", Distance: 1.076, Layer: 1}
	if got := resp.Tracepoints[0]; !reflect.DeepEqual(got, wantTracepoint) {
		t.Errorf("Tracepoint =\n%s\nwant\n%s", jsonForTest(t, got), jsonForTest(t, wantTracepoint))
	}
	wantMatching := mapbox.Matching{
		Confidence: 0.98, Distance: 126.467, Duration: 32.522, Weight: 39.211, WeightName: "auto",
		Legs: []mapbox.Leg{{Summary: "West 44th Street", Distance: 126.467, Duration: 32.522, Weight: 39.211}},
	}
	if got := resp.Matchings[0]; !reflect.DeepEqual(got, wantMatching) {
		t.Errorf("Matching =\n%s\nwant\n%s", jsonForTest(t, got), jsonForTest(t, wantMatching))
	}
}

// ignoredMapMatchFields are fields of real responses that MapMatchResponse
// deliberately does not decode: intersection fields absent from the API docs,
// via_waypoints (only meaningful with the unsupported waypoints parameter) and
// uuid (documented for the Directions API only).
var ignoredMapMatchFields = map[string]bool{
	".uuid":                             true,
	".matchings[].legs[].via_waypoints": true,
	".matchings[].legs[].steps[].intersections[].weight":        true,
	".matchings[].legs[].steps[].intersections[].turn_duration": true,
	".matchings[].legs[].steps[].intersections[].turn_weight":   true,
}

// TestMapMatch_RealResponses decodes recorded Mapbox API responses and checks
// that every field survives a decode/encode round trip with its value, except
// ignoredMapMatchFields. It cannot tell which Go field a value lands in; the
// *Decoded tests cover that.
func TestMapMatch_RealResponses(t *testing.T) {
	for _, tt := range []struct {
		name string
		file string
	}{
		// All six annotations, without steps. Request not recorded.
		{name: "annotations", file: "testdata/mapmatch_annotations.json"},
		// GET /matching/v5/mapbox/driving/-73.985567,40.757145;-73.984251,40.7566;-73.982693,40.755929;-73.98221,40.755734
		// ?annotations=maxspeed,distance,duration,speed,congestion,congestion_numeric
		// &geometries=geojson&overview=full&steps=true&tidy=true
		{name: "annotations and steps", file: "testdata/mapmatch_annotations_steps.json"},
		// The same request with the mapbox/driving-traffic profile.
		{name: "driving-traffic", file: "testdata/mapmatch_driving_traffic.json"},
		// GET /matching/v5/mapbox/driving/9.646433,51.415004;9.645317,51.414993
		// ?annotations=maxspeed&geometries=geojson&overview=full&steps=true&tidy=true
		{name: "tracepoint layer", file: "testdata/mapmatch_tracepoint_layer.json"},
		// GET /matching/v5/mapbox/driving/9.512444,51.309297;9.513849,51.312186
		// ?annotations=maxspeed&geometries=geojson&overview=full&steps=true&tidy=true
		{name: "rotary", file: "testdata/mapmatch_rotary.json"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := os.ReadFile(tt.file)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(mapMatchResponseForTest(t, string(raw)))
			if err != nil {
				t.Fatal(err)
			}
			var want, got any
			if err := json.Unmarshal(raw, &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(encoded, &got); err != nil {
				t.Fatal(err)
			}
			var diffs []string
			jsonDiff("", want, got, &diffs)
			if len(diffs) > 0 {
				slices.Sort(diffs)
				t.Errorf("fields lost or changed by decoding:\n  %s", strings.Join(diffs, "\n  "))
			}
		})
	}
}

// jsonDiff appends the paths in want that are missing from got or differ in
// value. Array elements are written as []. Paths in ignoredMapMatchFields and
// empty arrays missing from got (dropped by omitempty) are skipped. Other zero
// values dropped by omitempty (e.g. "traffic_signal": false) are reported as
// missing; none occur in the current fixtures.
func jsonDiff(path string, want, got any, diffs *[]string) {
	switch w := want.(type) {
	case map[string]any:
		g, _ := got.(map[string]any)
		for k, wv := range w {
			p := path + "." + k
			if ignoredMapMatchFields[p] {
				continue
			}
			gv, ok := g[k]
			if !ok {
				if arr, isArr := wv.([]any); isArr && len(arr) == 0 {
					continue
				}
				*diffs = append(*diffs, p+": missing")
				continue
			}
			jsonDiff(p, wv, gv, diffs)
		}
	case []any:
		g, _ := got.([]any)
		if len(g) != len(w) {
			*diffs = append(*diffs, fmt.Sprintf("%s: %d elements, want %d", path, len(g), len(w)))
			return
		}
		for i := range w {
			jsonDiff(path+"[]", w[i], g[i], diffs)
		}
	default:
		if want != got {
			*diffs = append(*diffs, fmt.Sprintf("%s: %v, want %v", path, got, want))
		}
	}
}

// mapMatchRequestForTest sends req through a fake transport and returns the
// request path and the form body parameters.
func mapMatchRequestForTest(t *testing.T, req *mapbox.MapMatchRequest) (string, url.Values) {
	t.Helper()
	var got *http.Request
	client := mapbox.NewClient(mapbox.WithAccessToken("t"), mapbox.WithTransport(recordRequest(&got, `{"code": "Ok"}`)))
	if _, err := client.MapMatch(context.Background(), req); err != nil {
		t.Fatalf("MapMatch error: %v", err)
	}
	form, err := url.ParseQuery(readBody(t, got))
	if err != nil {
		t.Fatalf("parse form: %v", err)
	}
	return got.URL.Path, form
}

// mapMatchResponseForTest returns the MapMatch result for a response with body.
func mapMatchResponseForTest(t *testing.T, body string) *mapbox.MapMatchResponse {
	t.Helper()
	client := mapbox.NewClient(mapbox.WithAccessToken("t"), mapbox.WithTransport(respond(http.StatusOK, body)))
	resp, err := client.MapMatch(context.Background(), &mapbox.MapMatchRequest{
		Coordinates: []mapbox.Coordinate{{1, 2}, {3, 4}},
		Steps:       true,
	})
	if err != nil {
		t.Fatalf("MapMatch error: %v", err)
	}
	return resp
}

func TestEncodeCoordinates(t *testing.T) {
	_, form := mapMatchRequestForTest(t, &mapbox.MapMatchRequest{Coordinates: []mapbox.Coordinate{
		{Longitude: 13.4, Latitude: 52.5},
		{Longitude: -0.1278, Latitude: 51.5074},
	}})
	want := "13.4,52.5;-0.1278,51.5074"
	if got := form.Get("coordinates"); got != want {
		t.Errorf("encodeCoordinates = %q, want %q", got, want)
	}
}

func TestCodeIsSuccess(t *testing.T) {
	if !mapbox.CodeOK.IsSuccess() {
		t.Error("CodeOK.IsSuccess() should be true")
	}
	for _, code := range []mapbox.Code{
		mapbox.CodeNoMatch,
		mapbox.CodeNoSegment,
		mapbox.CodeInvalidInput,
		mapbox.CodeProfileNotFound,
		mapbox.CodeTooManyCoordinates,
	} {
		if code.IsSuccess() {
			t.Errorf("%q.IsSuccess() should be false", code)
		}
	}
}
