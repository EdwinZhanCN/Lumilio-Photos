// Package place is the pure side of the place unit: the geocoding aggregate
// (the old foundation/settings Geocoding, amendment 408), the place key, the
// state tables of the machines location-cluster-geocode, location-projection
// and location-resolution-pipeline, and the decisions of their transitions
// (DESIGN 5; machine files migration/design/machines/location-*.md). The rows
// live in location_clusters, location_projection_state and
// location_resolution_pipeline_state and are written only by place/store.
package place

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

var (
	// ErrInvalid is a value the old validator refused: a geocoding setting
	// outside its rules, a place key that does not decode (answered 400).
	ErrInvalid = errors.New("place: invalid value")
	// ErrStale is a prepared result computed against an obsolete source or
	// geocoding revision (legacy: places.ErrLocationProjectionStale). A stale
	// commit is a successful no-op at the delivery boundary.
	ErrStale = errors.New("place: the prepared result is stale")
	// ErrIncomplete is a prepared projection or a commit that names no scope
	// or no revision (legacy: "location projection commit is incomplete").
	ErrIncomplete = errors.New("place: the commit is incomplete")
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a programming error, never a request's.
	ErrTarget = errors.New("place: the cell does not take that state")
)

// The old numbers (legacy: server/internal/places/service.go:29-44).
const (
	// MaxClustersPerRun is the clusters one resolution batch geocodes.
	MaxClustersPerRun = 25
	// MaxProviderAttempts is the attempts after which a cluster is failed.
	MaxProviderAttempts = 8
	// MaxReverseGeocodeBody bounds a provider response.
	MaxReverseGeocodeBody = 1 << 20
	// CacheTTL is how long a reverse geocode result is reused.
	CacheTTL = 30 * 24 * time.Hour
	// MaxMembershipMutationsPerTransaction and MaxWriteTransactionsPerTurn
	// bound one rebuild turn: each mutation applies at most this many indexed
	// membership statements plus one cluster-row mutation, and a turn at most
	// this many mutations.
	MaxMembershipMutationsPerTransaction = 16
	MaxWriteTransactionsPerTurn          = 8
	// ProviderMinInterval is the pause between two provider requests.
	ProviderMinInterval = time.Second
	// MinNextDelay is the shortest snooze of a resolution delivery that has
	// clusters left.
	MinNextDelay = time.Second
	// Precision is the geohash precision of every cluster.
	Precision = 7
	// DefaultPlacesLimit and MaxPlacesLimit are the places page's (the service
	// fell back to the default outside 1..max).
	DefaultPlacesLimit = 100
	MaxPlacesLimit     = 500
)

// The geocoding aggregate's names and limits (legacy: foundation/settings/settings.go:13-24).
const (
	ProviderDisabled  = "disabled"
	ProviderNominatim = "nominatim"

	DefaultEndpoint  = "https://nominatim.openstreetmap.org/reverse"
	DefaultLanguage  = "en"
	DefaultUserAgent = "Lumilio-Photos/1.0"

	MaxEndpointBytes  = 2048
	MaxLanguageBytes  = 64
	MaxUserAgentBytes = 512
)

// Geocoding is the complete administrator-owned reverse-geocoding aggregate.
// It is persisted in place_geocoding and has no representation in the
// manifest.
type Geocoding struct {
	Provider          string
	NominatimEndpoint string
	Language          string
	UserAgent         string
}

// DefaultGeocoding is the aggregate of a catalog that was never configured.
func DefaultGeocoding() Geocoding {
	return Geocoding{
		Provider:          ProviderDisabled,
		NominatimEndpoint: DefaultEndpoint,
		Language:          DefaultLanguage,
		UserAgent:         DefaultUserAgent,
	}
}

// Normalize validates and canonicalizes one aggregate before persistence or
// comparison. The endpoint permits loopback and private-network hosts: an
// authenticated administrator may operate a local Nominatim server. Every
// refusal wraps ErrInvalid (the old settings update answered 400).
func (c Geocoding) Normalize() (Geocoding, error) {
	provider := strings.ToLower(strings.TrimSpace(c.Provider))
	if provider != ProviderDisabled && provider != ProviderNominatim {
		return Geocoding{}, invalidf("geocoding provider must be %q or %q", ProviderDisabled, ProviderNominatim)
	}
	endpoint, err := normalizeEndpoint(c.NominatimEndpoint)
	if err != nil {
		return Geocoding{}, err
	}
	if err := validateText("language", c.Language, MaxLanguageBytes, true); err != nil {
		return Geocoding{}, err
	}
	if err := validateText("user agent", c.UserAgent, MaxUserAgentBytes, true); err != nil {
		return Geocoding{}, err
	}
	return Geocoding{
		Provider:          provider,
		NominatimEndpoint: endpoint,
		Language:          strings.ToLower(strings.TrimSpace(c.Language)),
		UserAgent:         strings.TrimSpace(c.UserAgent),
	}, nil
}

// Validate is Normalize without the value.
func (c Geocoding) Validate() error {
	_, err := c.Normalize()
	return err
}

// IsEnabled reports the provider that resolves names (not "disabled").
func (c Geocoding) IsEnabled() bool {
	return strings.EqualFold(strings.TrimSpace(c.Provider), ProviderNominatim)
}

// SourceKey identifies the provider result source. The user agent is
// excluded by design: it changes request identity, not the place-name result
// identity. An aggregate that does not normalize has the key "".
func (c Geocoding) SourceKey() string {
	n, err := c.Normalize()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(n.Provider + n.NominatimEndpoint + n.Language))
	return hex.EncodeToString(sum[:])
}

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

func normalizeEndpoint(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if err := validateText("endpoint", trimmed, MaxEndpointBytes, false); err != nil {
		return "", err
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", invalidf("geocoding endpoint is not a valid URL: %v", err)
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", invalidf("geocoding endpoint must use http or https")
	}
	if parsed.Host == "" {
		return "", invalidf("geocoding endpoint must have a host")
	}
	if parsed.User != nil {
		return "", invalidf("geocoding endpoint must not contain credentials")
	}
	if parsed.Fragment != "" {
		return "", invalidf("geocoding endpoint must not contain a fragment")
	}
	parsed.Host = strings.ToLower(parsed.Host)
	canonical := parsed.String()
	if len([]byte(canonical)) > MaxEndpointBytes {
		return "", invalidf("geocoding endpoint must be at most %d bytes", MaxEndpointBytes)
	}
	return canonical, nil
}

func validateText(name, value string, maxBytes int, rejectHeaderControls bool) error {
	if rejectHeaderControls {
		for _, b := range []byte(value) {
			if b < 0x20 || b == 0x7f {
				return invalidf("geocoding %s contains invalid HTTP header bytes", name)
			}
		}
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return invalidf("geocoding %s must be non-empty", name)
	}
	if len([]byte(value)) > maxBytes {
		return invalidf("geocoding %s must be at most %d bytes", name, maxBytes)
	}
	return nil
}

// ReverseResult is what a provider answered for one point: the names and the
// raw response that the cache keeps.
type ReverseResult struct {
	Label, Country, Region, City string
	Raw                          []byte
}

// ProviderError is a failed provider call: whether it may be retried, the
// pause the provider asked for, and the cause.
type ProviderError struct {
	Retryable  bool
	RetryAfter time.Duration
	StatusCode int
	Cause      error
}

func (e *ProviderError) Error() string {
	if e.Cause == nil {
		return "reverse geocoding provider failed"
	}
	return e.Cause.Error()
}

// Unwrap is the cause.
func (e *ProviderError) Unwrap() error { return e.Cause }

// RetryDelay is the pause before the attempt that follows the attempt-th
// failed one: 5 s doubled per earlier failure up to 5 min, raised to the
// provider's Retry-After, and never more than an hour (legacy:
// service.go:1000-1018).
func RetryDelay(attempt int64, retryAfter time.Duration) time.Duration {
	delay := 5 * time.Second
	for i := int64(1); i < attempt; i++ {
		if delay >= 5*time.Minute {
			delay = 5 * time.Minute
			break
		}
		delay *= 2
	}
	if delay > 5*time.Minute {
		delay = 5 * time.Minute
	}
	if retryAfter > delay {
		delay = retryAfter
	}
	if delay > time.Hour {
		delay = time.Hour
	}
	return delay
}

// Key is a named place: the lower-cased, trimmed name, region and country
// that places are grouped by, and the identity the place channel of search
// and the web client use (legacy: places.go:46-73).
type Key struct{ Name, Region, Country string }

type keyPayload struct {
	Name    string `json:"n"`
	Region  string `json:"r"`
	Country string `json:"c"`
}

func fold(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// EncodeKey builds the URL-safe canonical key of a named place.
func EncodeKey(name, region, country string) string {
	raw, _ := json.Marshal(keyPayload{Name: fold(name), Region: fold(region), Country: fold(country)})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// DecodeKey decodes a place key into its lower-case components. A key that is
// not base64url, not the payload, or names no place is ErrInvalid.
func DecodeKey(key string) (Key, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(key))
	if err != nil {
		return Key{}, invalidf("invalid place_key: %v", err)
	}
	var p keyPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return Key{}, invalidf("invalid place_key payload: %v", err)
	}
	if fold(p.Name) == "" {
		return Key{}, invalidf("invalid place_key: missing name")
	}
	return Key{Name: fold(p.Name), Region: fold(p.Region), Country: fold(p.Country)}, nil
}

// Cluster is one location cluster as the list serves it.
type Cluster struct {
	ID         string
	Owner      int64
	Repository string
	Geohash    string
	Precision  int32
	Latitude   float64
	Longitude  float64
	PhotoCount int32
	Label      *string
	Country    *string
	Region     *string
	City       *string
	Provider   *string
	Status     ClusterState
	GeocodedAt *time.Time
}

// Summary is one named place grouping one or more resolved clusters.
type Summary struct {
	Key           string
	Name          string
	Region        *string
	Country       *string
	AssetCount    int64
	CoverAsset    *string
	Latitude      float64
	Longitude     float64
	LatestTakenAt *time.Time
}

// SummaryOf is the service's mapping of one grouped row: the key from the
// three folded parts, the region and country left out when they only repeat
// the name (legacy: places.go:136-151).
func SummaryOf(name, region, country string) (key string, r, c *string) {
	key = EncodeKey(name, region, country)
	if region != "" && !strings.EqualFold(region, name) {
		v := region
		r = &v
	}
	if country != "" && !strings.EqualFold(country, name) {
		v := country
		c = &v
	}
	return key, r, c
}

// PlacesPage is the page of ListPlaces: a limit outside 1..500 is 100 and a
// negative offset 0 (legacy: places.go:84-92); the router has already
// refused a request outside the contract's bounds.
func PlacesPage(limit, offset int) (int, int) {
	if limit <= 0 || limit > MaxPlacesLimit {
		limit = DefaultPlacesLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// NextSlot claims the next provider start: at is now, or the instant the last
// claimed slot frees when that is later, and after is the instant the slot
// after this one frees. Two starts are at least ProviderMinInterval apart
// whatever asks and whenever (legacy: requestPacer.acquire).
func NextSlot(now, next time.Time) (at, after time.Time) {
	at = now
	if next.After(at) {
		at = next
	}
	return at, at.Add(ProviderMinInterval)
}
