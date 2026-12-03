package mapbox

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Coordinate is a geographic coordinate with longitude and latitude.
type Coordinate struct {
	// Longitude is the east-west position in decimal degrees.
	Longitude float64
	// Latitude is the north-south position in decimal degrees.
	Latitude float64
}

// MapMatchProfile is a Mapbox routing profile. It is an alias of string so that
// callers can assign plain strings to [MapMatchRequest.Profile].
type MapMatchProfile = string

const (
	// MapMatchProfileDriving matches car travel.
	MapMatchProfileDriving MapMatchProfile = "mapbox/driving"
	// MapMatchProfileDrivingTraffic matches car travel informed by traffic data.
	MapMatchProfileDrivingTraffic MapMatchProfile = "mapbox/driving-traffic"
	// MapMatchProfileWalking matches pedestrian and hiking travel.
	MapMatchProfileWalking MapMatchProfile = "mapbox/walking"
	// MapMatchProfileCycling matches bicycle travel.
	MapMatchProfileCycling MapMatchProfile = "mapbox/cycling"
)

// MapMatchAnnotation is per-segment metadata returned in [Leg.Annotation].
type MapMatchAnnotation string

const (
	// MapMatchAnnotationDistance returns the distance between coordinates, in meters.
	MapMatchAnnotationDistance MapMatchAnnotation = "distance"
	// MapMatchAnnotationDuration returns the duration between coordinates, in seconds.
	MapMatchAnnotationDuration MapMatchAnnotation = "duration"
	// MapMatchAnnotationSpeed returns the speed between coordinates, in meters per second.
	MapMatchAnnotationSpeed MapMatchAnnotation = "speed"
	// MapMatchAnnotationCongestion returns the congestion level between coordinates.
	// Only meaningful for [MapMatchProfileDrivingTraffic]; other profiles return
	// "unknown" for every segment.
	MapMatchAnnotationCongestion MapMatchAnnotation = "congestion"
	// MapMatchAnnotationCongestionNumeric returns the congestion level (0-100) between coordinates.
	// Only meaningful for [MapMatchProfileDrivingTraffic]; null elements mean the
	// congestion is unknown.
	MapMatchAnnotationCongestionNumeric MapMatchAnnotation = "congestion_numeric"
	// MapMatchAnnotationMaxSpeed returns the speed limit between coordinates (beta).
	// Only available for [MapMatchProfileDriving] and [MapMatchProfileDrivingTraffic].
	MapMatchAnnotationMaxSpeed MapMatchAnnotation = "maxspeed"
)

// MapMatchOverview is the type of overview geometry returned in [Matching.Geometry].
type MapMatchOverview string

const (
	// MapMatchOverviewFull returns the most detailed geometry available.
	MapMatchOverviewFull MapMatchOverview = "full"
	// MapMatchOverviewSimplified returns a geometry simplified to the zoom level
	// at which the route can be displayed in full.
	MapMatchOverviewSimplified MapMatchOverview = "simplified"
	// MapMatchOverviewFalse returns no overview geometry.
	MapMatchOverviewFalse MapMatchOverview = "false"
)

// MapMatchRequest is the request for the Mapbox Map Matching API v5.
type MapMatchRequest struct {
	// Profile is the Mapbox routing profile. Defaults to [MapMatchProfileDriving] if empty.
	Profile MapMatchProfile
	// Coordinates is the sequence of GPS coordinates to match.
	// Must contain between 2 and 100 coordinates.
	Coordinates []Coordinate
	// Radiuses is the per-coordinate uncertainty radius in meters (0–50).
	// If provided, must have the same length as Coordinates.
	// 25m is a reasonable starting value for fleet GPS noise tolerance.
	Radiuses []float64
	// Timestamps is the per-coordinate Unix timestamp in seconds.
	// If provided, must have the same length as Coordinates and be in
	// ascending order. Highly recommended by Mapbox for quality matching.
	Timestamps []float64
	// Tidy removes clusters and re-samples the trace for improved matching.
	// Defaults to true when nil. Set to a non-nil false to disable.
	Tidy *bool
	// Overview is the type of overview geometry. Defaults to [MapMatchOverviewFull] if empty.
	Overview MapMatchOverview
	// Annotations lists the per-segment metadata to return. Requires Overview
	// [MapMatchOverviewFull]. Defaults to [MapMatchAnnotationDuration] if empty
	// and Overview is full.
	Annotations []MapMatchAnnotation
	// Steps returns turn-by-turn steps in [Leg.Steps].
	Steps bool
	// Language is the language of turn-by-turn instructions (e.g. "en", "de").
	// Requires Steps. Mapbox falls back to "en" for unsupported codes.
	Language string
}

// MapMatchResponse is the response from the Mapbox Map Matching API.
type MapMatchResponse struct {
	// Code is the Mapbox response code. Check Code.IsSuccess() for a successful match.
	// HTTP 200 is returned for both successful and semantic-failure cases (e.g. NoMatch).
	Code Code `json:"code"`
	// Message contains additional detail, set when Code is not Ok.
	Message string `json:"message,omitempty"`
	// Matchings contains the matched route segments, ordered by confidence descending.
	Matchings []Matching `json:"matchings"`
	// Tracepoints is a per-input-coordinate array. A nil element indicates the
	// corresponding input coordinate could not be matched to a road.
	Tracepoints []*Tracepoint `json:"tracepoints"`
}

// Matching is a single matched route segment.
type Matching struct {
	// Confidence is the level of confidence in the match, from 0 (low) to 1 (high).
	Confidence float64 `json:"confidence"`
	// Geometry is the matched route geometry as a GeoJSON LineString.
	// Nil when Overview is [MapMatchOverviewFalse].
	Geometry *GeoJSONGeometry `json:"geometry"`
	// Distance is the matched distance in metres.
	Distance float64 `json:"distance"`
	// Duration is the estimated travel time in seconds.
	Duration float64 `json:"duration"`
	// Weight is the weight of the matching, in the units described by WeightName.
	Weight float64 `json:"weight"`
	// WeightName is the name of the weight metric, e.g. "auto" or "routability".
	WeightName string `json:"weight_name"`
	// Legs contains one route leg per consecutive waypoint pair in this matching.
	Legs []Leg `json:"legs"`
}

// Leg is a route leg between two consecutive waypoints in a matching.
type Leg struct {
	// Distance is the distance traveled between the waypoints, in meters.
	Distance float64 `json:"distance"`
	// Duration is the estimated travel time between the waypoints, in seconds.
	Duration float64 `json:"duration"`
	// Weight is the weight of the leg, in the units described by [Matching.WeightName].
	Weight float64 `json:"weight"`
	// Summary is a summary of the major roads traversed in the leg.
	Summary string `json:"summary"`
	// Annotation contains per-segment metadata when annotations are requested.
	Annotation *LegAnnotation `json:"annotation,omitempty"`
	// Steps contains the turn-by-turn steps when Steps is requested.
	Steps []Step `json:"steps,omitempty"`
	// Admins lists the administrative boundaries the leg travels through.
	// [Intersection.AdminIndex] indexes into it.
	Admins []Admin `json:"admins,omitempty"`
}

// LegAnnotation holds per-geometry-segment metadata for a route leg.
// The length of each array equals the number of geometry coordinate pairs
// minus one for this leg (i.e., the number of segments).
type LegAnnotation struct {
	// Distance is the distance in meters for each geometry segment in the leg.
	Distance []float64 `json:"distance,omitempty"`
	// Duration is the duration in seconds for each geometry segment in the leg.
	Duration []float64 `json:"duration,omitempty"`
	// Speed is the average speed in meters per second for each geometry segment in the leg.
	Speed []float64 `json:"speed,omitempty"`
	// Congestion is the congestion level for each geometry segment in the leg:
	// "severe", "heavy", "moderate", "low" or "unknown".
	Congestion []string `json:"congestion,omitempty"`
	// CongestionNumeric is the congestion level (0-100) for each geometry segment
	// in the leg. A nil element means the congestion is unknown.
	CongestionNumeric []*float64 `json:"congestion_numeric,omitempty"`
	// MaxSpeed is the posted speed limit for each geometry segment in the leg.
	MaxSpeed []MaxSpeed `json:"maxspeed,omitempty"`
}

// MaxSpeed is a posted speed limit. Either Speed and Unit are set, or Unknown
// or None is true.
type MaxSpeed struct {
	// Speed is the legal or advisory speed limit, in Unit.
	Speed float64 `json:"speed,omitempty"`
	// Unit is "km/h" or "mph".
	Unit string `json:"unit,omitempty"`
	// Unknown is true if the speed limit is not known.
	Unknown bool `json:"unknown,omitempty"`
	// None is true if there is no speed limit (e.g. German Autobahn).
	None bool `json:"none,omitempty"`
}

// Admin is an administrative boundary a [Leg] travels through.
type Admin struct {
	// CountryCode is the ISO 3166-1 alpha-2 country code, e.g. "US".
	CountryCode string `json:"iso_3166_1"`
	// CountryCodeAlpha3 is the ISO 3166-1 alpha-3 country code, e.g. "USA".
	CountryCodeAlpha3 string `json:"iso_3166_1_alpha3"`
}

// Step is a turn-by-turn route step: one maneuver and the travel to the next step.
type Step struct {
	// Maneuver is the maneuver at the start of the step.
	Maneuver Maneuver `json:"maneuver"`
	// Distance is the distance from the maneuver to the next step, in meters.
	Distance float64 `json:"distance"`
	// Duration is the estimated travel time from the maneuver to the next step, in seconds.
	Duration float64 `json:"duration"`
	// Weight is the weight of the step.
	Weight float64 `json:"weight"`
	// Geometry is the geometry from this step to the next as a GeoJSON LineString.
	Geometry *GeoJSONGeometry `json:"geometry"`
	// Name is the name of the road or path of the step.
	Name string `json:"name"`
	// Ref lists the road designations, separated by semicolons. Optional.
	Ref string `json:"ref,omitempty"`
	// Destinations are the destinations of the road or path. Optional.
	Destinations string `json:"destinations,omitempty"`
	// Exits are the exit numbers or names of the road or path. Optional.
	Exits string `json:"exits,omitempty"`
	// DrivingSide is the legal driving side: "left" or "right".
	DrivingSide string `json:"driving_side"`
	// Mode is the mode of transportation, e.g. "driving", "walking", "ferry".
	Mode string `json:"mode"`
	// Pronunciation is an IPA phonetic transcription of Name. Optional.
	Pronunciation string `json:"pronunciation,omitempty"`
	// RotaryName is the name of the rotary for rotary maneuvers. Optional.
	RotaryName string `json:"rotary_name,omitempty"`
	// RotaryPronunciation is an IPA phonetic transcription of RotaryName. Optional.
	RotaryPronunciation string `json:"rotary_pronunciation,omitempty"`
	// Intersections lists all intersections along the step.
	Intersections []Intersection `json:"intersections"`
	// SpeedLimitSign is the speed limit sign design: "mutcd" or "vienna".
	// Only set when Annotations include [MapMatchAnnotationMaxSpeed].
	SpeedLimitSign string `json:"speedLimitSign,omitempty"`
	// SpeedLimitUnit is the local speed unit: "km/h" or "mph".
	// Only set when Annotations include [MapMatchAnnotationMaxSpeed].
	SpeedLimitUnit string `json:"speedLimitUnit,omitempty"`
}

// Maneuver is the maneuver at the start of a [Step].
type Maneuver struct {
	// Type is the maneuver type, e.g. "turn", "depart", "arrive", "roundabout".
	Type string `json:"type"`
	// Modifier is the direction change, e.g. "left", "slight right", "uturn". Optional.
	Modifier string `json:"modifier,omitempty"`
	// Instruction is the human-readable instruction, in the requested Language.
	Instruction string `json:"instruction"`
	// Location is the maneuver coordinate as [longitude, latitude].
	Location []float64 `json:"location"`
	// BearingBefore is the clockwise angle from true north before the maneuver (0-360).
	BearingBefore float64 `json:"bearing_before"`
	// BearingAfter is the clockwise angle from true north after the maneuver (0-360).
	BearingAfter float64 `json:"bearing_after"`
	// Exit is the number of the exit to take, e.g. for roundabout and rotary maneuvers.
	// Nil if not set.
	Exit *int `json:"exit,omitempty"`
}

// Intersection is an intersection along a [Step].
type Intersection struct {
	// Location is the intersection coordinate as [longitude, latitude].
	Location []float64 `json:"location"`
	// Bearings are the bearings of all roads at the intersection.
	Bearings []float64 `json:"bearings"`
	// Entry reports per Bearings entry whether that road may be entered on a valid route.
	Entry []bool `json:"entry"`
	// In is the index into Bearings and Entry of the road before the intersection.
	// Nil for departure maneuvers.
	In *int `json:"in,omitempty"`
	// Out is the index into Bearings and Entry of the road after the intersection.
	// Nil for arrival maneuvers.
	Out *int `json:"out,omitempty"`
	// Classes are the classes of the road exiting the intersection, e.g. "toll", "motorway".
	Classes []string `json:"classes,omitempty"`
	// Lanes are the turn lanes at the intersection, from left to right. Optional.
	Lanes []Lane `json:"lanes,omitempty"`
	// GeometryIndex is the zero-based index into the leg geometry.
	// Nil for [MapMatchProfileCycling].
	GeometryIndex *int `json:"geometry_index,omitempty"`
	// Duration is the time to traverse the intersection, in seconds.
	// Only set for [MapMatchProfileDriving] and [MapMatchProfileDrivingTraffic].
	Duration float64 `json:"duration,omitempty"`
	// TunnelName is the name of the tunnel the exiting road continues in. Optional.
	TunnelName string `json:"tunnel_name,omitempty"`
	// MapboxStreetsV8 describes the road exiting the intersection.
	// Only set for [MapMatchProfileDriving] and [MapMatchProfileDrivingTraffic].
	MapboxStreetsV8 *MapboxStreetsV8 `json:"mapbox_streets_v8,omitempty"`
	// IsUrban reports whether the exiting road is in an urban area.
	// Only set for [MapMatchProfileDriving] and [MapMatchProfileDrivingTraffic].
	IsUrban *bool `json:"is_urban,omitempty"`
	// AdminIndex is the index into [Leg.Admins] for this intersection.
	// Only set for [MapMatchProfileDriving] and [MapMatchProfileDrivingTraffic].
	AdminIndex *int `json:"admin_index,omitempty"`
	// RestStop describes a rest stop passed at the intersection. Optional.
	RestStop *RestStop `json:"rest_stop,omitempty"`
	// TollCollection describes a toll collection point at the intersection. Optional.
	TollCollection *TollCollection `json:"toll_collection,omitempty"`
	// RailwayCrossing reports whether there is a railway crossing.
	RailwayCrossing bool `json:"railway_crossing,omitempty"`
	// TrafficSignal reports whether there is a traffic signal.
	TrafficSignal bool `json:"traffic_signal,omitempty"`
	// StopSign reports whether there is a stop sign.
	StopSign bool `json:"stop_sign,omitempty"`
	// YieldSign reports whether there is a yield sign.
	YieldSign bool `json:"yield_sign,omitempty"`
}

// MapboxStreetsV8 describes a road per the Mapbox Streets v8 road specification.
type MapboxStreetsV8 struct {
	// Class is the road class, e.g. "motorway", "primary", "street".
	Class string `json:"class"`
}

// RestStop is a rest stop along a route.
type RestStop struct {
	// Type is the rest stop type, e.g. "rest_area" or "service_area".
	Type string `json:"type"`
	// Name is the name of the rest stop. Optional.
	Name string `json:"name,omitempty"`
}

// TollCollection is a toll collection point along a route.
type TollCollection struct {
	// Type is the toll collection type, e.g. "toll_booth" or "toll_gantry".
	Type string `json:"type"`
	// Name is the name of the toll collection point. Optional.
	Name string `json:"name,omitempty"`
}

// Lane is a turn lane at an [Intersection].
type Lane struct {
	// Valid reports whether the lane can be used to complete the maneuver.
	Valid bool `json:"valid"`
	// Active reports whether the lane is the preferred lane.
	// Only set for [MapMatchProfileDriving].
	Active *bool `json:"active,omitempty"`
	// ValidIndication is the indication that applies to the route, when Valid or Active is true.
	ValidIndication string `json:"valid_indication,omitempty"`
	// Indications are the lane's signs or road markings, e.g. "left", "straight".
	Indications []string `json:"indications"`
	// Access lists the vehicle types the lane is designated to. Optional.
	Access *LaneAccess `json:"access,omitempty"`
}

// LaneAccess lists the vehicle types a [Lane] is designated to.
type LaneAccess struct {
	// Designated are vehicle types, e.g. "bus", "taxi", "bicycle".
	Designated []string `json:"designated"`
}

// Tracepoint is a matched input coordinate. Nil tracepoints in
// MapMatchResponse.Tracepoints indicate coordinates that could not be matched.
type Tracepoint struct {
	// Location is the snapped coordinate as [longitude, latitude].
	Location []float64 `json:"location"`
	// WaypointIndex is the index of the corresponding waypoint in the matched route.
	WaypointIndex int `json:"waypoint_index"`
	// MatchingsIndex is the index into MapMatchResponse.Matchings that this point belongs to.
	MatchingsIndex int `json:"matchings_index"`
	// AlternativesCount is the number of alternative matches at this point. 0 = unambiguous.
	AlternativesCount int `json:"alternatives_count"`
	// Name is the road name at the snapped location.
	Name string `json:"name"`
	// Distance is the straight-line distance from the input coordinate to Location.
	// The API docs do not state the unit.
	Distance float64 `json:"distance"`
	// Layer is the Z-level of the road the coordinate snapped to, e.g. on bridges
	// or in tunnels. Zero when the level is unknown or the default level.
	Layer int `json:"layer,omitempty"`
}

// GeoJSONGeometry is the GeoJSON LineString geometry returned by the Map Matching API.
// Each element of Coordinates is a [longitude, latitude] pair, following GeoJSON axis order.
type GeoJSONGeometry struct {
	Type        string      `json:"type"`
	Coordinates [][]float64 `json:"coordinates"`
}

// MapMatch submits GPS coordinates to the Mapbox Map Matching API.
//
// A successful HTTP response with Code "NoMatch" or "NoSegment" is returned
// as (response, nil) — these are not Go errors. Callers should inspect
// response.Code and implement a degradation policy as needed
// (e.g. fall back to the raw input path when Code is not Ok or Confidence < 0.5).
//
// HTTP 4xx/5xx responses are returned as *[Error].
func (c *Client) MapMatch(ctx context.Context, req *MapMatchRequest) (_ *MapMatchResponse, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("mapbox: map match: %w", err)
		}
	}()

	if len(req.Coordinates) < 2 {
		return nil, fmt.Errorf("at least 2 coordinates required")
	}
	if len(req.Coordinates) > 100 {
		return nil, fmt.Errorf("at most 100 coordinates allowed per request")
	}
	if len(req.Radiuses) > 0 && len(req.Radiuses) != len(req.Coordinates) {
		return nil, fmt.Errorf("radiuses length (%d) must match coordinates length (%d)", len(req.Radiuses), len(req.Coordinates))
	}
	if len(req.Timestamps) > 0 && len(req.Timestamps) != len(req.Coordinates) {
		return nil, fmt.Errorf("timestamps length (%d) must match coordinates length (%d)", len(req.Timestamps), len(req.Coordinates))
	}
	if req.Language != "" && !req.Steps {
		return nil, fmt.Errorf("language requires steps")
	}
	overview := req.Overview
	if overview == "" {
		overview = MapMatchOverviewFull
	}
	if len(req.Annotations) > 0 && overview != MapMatchOverviewFull {
		return nil, fmt.Errorf("annotations require overview %q, got %q", MapMatchOverviewFull, overview)
	}

	profile := req.Profile
	if profile == "" {
		profile = MapMatchProfileDriving
	}
	annotations := req.Annotations
	if len(annotations) == 0 && overview == MapMatchOverviewFull {
		annotations = []MapMatchAnnotation{MapMatchAnnotationDuration}
	}

	form := url.Values{}
	form.Set("coordinates", encodeCoordinates(req.Coordinates))
	if len(req.Radiuses) > 0 {
		form.Set("radiuses", encodeFloats(req.Radiuses))
	}
	if len(req.Timestamps) > 0 {
		form.Set("timestamps", encodeFloats(req.Timestamps))
	}
	if req.Tidy == nil || *req.Tidy {
		form.Set("tidy", "true")
	}
	form.Set("geometries", "geojson")
	form.Set("overview", string(overview))
	if len(annotations) > 0 {
		names := make([]string, len(annotations))
		for i, a := range annotations {
			names[i] = string(a)
		}
		form.Set("annotations", strings.Join(names, ","))
	}
	if req.Steps {
		form.Set("steps", "true")
	}
	if req.Language != "" {
		form.Set("language", req.Language)
	}

	endpoint := fmt.Sprintf("%s/matching/v5/%s", c.baseURL, profile)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	httpResp, err := c.do(httpReq)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := httpResp.Body.Close(); cerr != nil {
			slog.WarnContext(ctx, "mapbox: failed to close map match response body", "error", cerr)
		}
	}()

	if httpResp.StatusCode != http.StatusOK {
		return nil, newResponseError(httpResp)
	}

	var result MapMatchResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &result, nil
}

// encodeCoordinates formats a coordinate slice as "lng,lat;lng,lat;..." for Mapbox.
// Mapbox requires longitude before latitude within each pair.
func encodeCoordinates(coords []Coordinate) string {
	parts := make([]string, len(coords))
	for i, c := range coords {
		parts[i] = strconv.FormatFloat(c.Longitude, 'f', -1, 64) +
			"," +
			strconv.FormatFloat(c.Latitude, 'f', -1, 64)
	}
	return strings.Join(parts, ";")
}

// encodeFloats formats a float64 slice as "v1;v2;v3;..." for Mapbox.
func encodeFloats(values []float64) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = strconv.FormatFloat(v, 'f', -1, 64)
	}
	return strings.Join(parts, ";")
}
