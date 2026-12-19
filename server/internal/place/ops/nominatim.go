package ops

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
)

// Nominatim is the reverse geocoder of the provider "nominatim" (legacy:
// nominatimGeocoder, service.go:1068-1188).
type Nominatim struct {
	client *http.Client
	clock  clock.Clock
}

// NewNominatim returns the client. The old client gave up after 10 s;
// TODO(port): there is no budget of that length (a budget is an amendment,
// DESIGN 6.5), so a request is bounded by the delivery's own deadline.
func NewNominatim(c clock.Clock) *Nominatim {
	return &Nominatim{client: &http.Client{}, clock: c}
}

// Reverse asks the endpoint of g for the names of a point. Every failure is a
// *place.ProviderError: a 429 or a 5xx and a transport failure are
// retryable, any other status, an oversized or undecodable body is not.
func (n *Nominatim) Reverse(dl wait.Deadline, g place.Geocoding, latitude, longitude float64) (place.ReverseResult, error) {
	if !g.IsEnabled() {
		return place.ReverseResult{}, &place.ProviderError{Cause: fmt.Errorf("reverse geocoder disabled")}
	}
	base, err := url.Parse(strings.TrimSpace(g.NominatimEndpoint))
	if err != nil {
		return place.ReverseResult{}, &place.ProviderError{Cause: fmt.Errorf("invalid nominatim endpoint: %w", err)}
	}
	query := base.Query()
	query.Set("format", "jsonv2")
	query.Set("lat", fmt.Sprintf("%.8f", latitude))
	query.Set("lon", fmt.Sprintf("%.8f", longitude))
	query.Set("zoom", "14")
	query.Set("addressdetails", "1")
	if lang := strings.TrimSpace(g.Language); lang != "" {
		query.Set("accept-language", lang)
	}
	base.RawQuery = query.Encode()

	ctx, cancel := dl.Context()
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return place.ReverseResult{}, &place.ProviderError{Cause: err}
	}
	req.Header.Set("User-Agent", strings.TrimSpace(g.UserAgent))
	resp, err := n.client.Do(req)
	if err != nil {
		return place.ReverseResult{}, &place.ProviderError{Retryable: true, Cause: err}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return place.ReverseResult{}, &place.ProviderError{
			Retryable:  resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500,
			RetryAfter: n.retryAfter(resp.Header.Get("Retry-After")),
			StatusCode: resp.StatusCode,
			Cause:      fmt.Errorf("nominatim returned status class %dxx", resp.StatusCode/100),
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, place.MaxReverseGeocodeBody+1))
	if err != nil {
		return place.ReverseResult{}, &place.ProviderError{Retryable: true, Cause: err}
	}
	if len(body) > place.MaxReverseGeocodeBody {
		return place.ReverseResult{}, &place.ProviderError{Cause: fmt.Errorf("nominatim response exceeds the configured size limit")}
	}
	var parsed struct {
		DisplayName string            `json:"display_name"`
		Name        string            `json:"name"`
		Address     map[string]string `json:"address"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return place.ReverseResult{}, &place.ProviderError{Cause: fmt.Errorf("decode nominatim response: %w", err)}
	}
	return place.ReverseResult{
		Label:   firstNonEmpty(parsed.DisplayName, parsed.Name),
		Country: firstNonEmpty(parsed.Address["country"]),
		Region:  firstNonEmpty(parsed.Address["state"], parsed.Address["region"], parsed.Address["province"]),
		City: firstNonEmpty(parsed.Address["city"], parsed.Address["town"], parsed.Address["village"],
			parsed.Address["municipality"], parsed.Address["county"]),
		Raw: body,
	}, nil
}

// retryAfter reads a Retry-After header: whole seconds or an HTTP date,
// never more than an hour, 0 for none or a malformed value.
func (n *Nominatim) retryAfter(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if seconds, err := strconv.ParseInt(raw, 10, 64); err == nil && seconds >= 0 {
		if seconds >= int64(time.Hour/time.Second) {
			return time.Hour
		}
		return time.Duration(seconds) * time.Second
	}
	when, err := http.ParseTime(raw)
	if err != nil {
		return 0
	}
	if delay := when.Sub(n.clock.Now()); delay > 0 {
		return min(delay, time.Hour)
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
