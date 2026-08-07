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

// GeocodeRequest is the request for Geocoding v6 Forward.
type GeocodeRequest struct {
	// Query is the search text (address, city name, etc.). Required, max 256 chars.
	Query string
	// Permanent requests Permanent tier geocoding, which permits storing results
	// indefinitely. Defaults to Temporary tier when false.
	Permanent bool
	// Countries restricts results to one or more ISO 3166-1 alpha-2 country codes.
	Countries []string
	// Types filters results to specific feature types (e.g. "address", "place").
	Types []string
	// Limit caps the number of results returned (max 10, default 5).
	Limit int
	// Language is an IETF language tag for result text (e.g. "fi", "en").
	Language string
	// BBox limits results to a bounding box (minLon,minLat,maxLon,maxLat).
	BBox *BoundingBox
	// Proximity biases results toward a coordinate.
	Proximity *Coordinate
	// Autocomplete enables partial-match results. Default true when omitted.
	// Set to a non-nil false to disable.
	Autocomplete *bool
}

// Geocode performs a forward geocode lookup using Geocoding v6.
func (c *Client) Geocode(ctx context.Context, req *GeocodeRequest) (_ *FeatureCollection, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("mapbox: geocode: %w", err)
		}
	}()

	if req.Query == "" {
		return nil, fmt.Errorf("query is required")
	}

	params := url.Values{}
	params.Set("q", req.Query)
	if req.Permanent {
		params.Set("permanent", "true")
	}
	if len(req.Countries) > 0 {
		params.Set("country", strings.Join(req.Countries, ","))
	}
	if len(req.Types) > 0 {
		params.Set("types", strings.Join(req.Types, ","))
	}
	if req.Limit > 0 {
		params.Set("limit", strconv.Itoa(req.Limit))
	}
	if req.Language != "" {
		params.Set("language", req.Language)
	}
	if req.BBox != nil {
		params.Set("bbox", formatBBoxParam(req.BBox))
	}
	if req.Proximity != nil {
		params.Set("proximity", formatCoordParam(req.Proximity.Longitude, req.Proximity.Latitude))
	}
	if req.Autocomplete != nil && !*req.Autocomplete {
		params.Set("autocomplete", "false")
	}

	endpoint := c.baseURL + "/search/geocode/v6/forward?" + params.Encode()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	httpResp, err := c.do(httpReq)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := httpResp.Body.Close(); cerr != nil {
			slog.WarnContext(ctx, "mapbox: failed to close geocode response body", "error", cerr)
		}
	}()

	if httpResp.StatusCode != http.StatusOK {
		return nil, newResponseError(httpResp)
	}

	var result FeatureCollection
	if err := json.NewDecoder(httpResp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &result, nil
}
