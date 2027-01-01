package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
	placestore "lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/settings"
)

// Settings is the only writer of the settings table, and of place_geocoding
// when a PATCH moves the geocoding block (through place/store).
type Settings struct{}

// Stored is the system settings as the catalog holds them: the settings row
// (the seed while none is written), the geocoding aggregate and the sealed
// credential.
type Stored struct {
	Settings  settings.Settings
	Geocoding place.Geocoding
	// Sealed is the sealed API key, nil when none is stored.
	Sealed []byte
}

func load(q db.Query) (settings.Settings, []byte, error) {
	r, err := getSettings(q)
	if errors.Is(err, db.ErrNoRows) {
		return settings.Seed(), nil, nil
	}
	if err != nil {
		return settings.Settings{}, nil, fmt.Errorf("read settings: %w", err)
	}
	var s settings.Settings
	s.LLM.AgentEnabled, s.LLM.KeyConfigured = r.LLMAgentEnabled == 1, r.LLMAPIKeyConfigured == 1
	s.LLM.Provider, s.LLM.ModelName, s.LLM.BaseURL = r.LLMProvider, r.LLMModelName, r.LLMBaseURL
	s.ML.SemanticEnabled, s.ML.BioCLIPEnabled, s.ML.OCREnabled, s.ML.FaceEnabled, s.ML.VideoSemanticEnabled = r.MLSemanticEnabled == 1, r.MLBioclipEnabled == 1, r.MLOCREnabled == 1, r.MLFaceEnabled == 1, r.MLVideoSemanticEnabled == 1
	s.ML.VideoMaxFrames, s.ML.VideoLongThresholdSeconds = int32(r.MLVideoMaxFrames), int32(r.MLVideoLongThresholdSeconds)
	s.ML.VideoSceneThreshold = r.MLVideoSceneThreshold
	s.Backup = settings.Backup{Enabled: r.BackupEnabled == 1, IntervalHours: int32(r.BackupIntervalHours), KeepLast: int32(r.BackupKeepLast)}
	s.Registration.Open = r.RegistrationOpen == 1
	s.Tailscale.Enabled = r.TailscaleEnabled == 1
	if r.UpdatedAt.Valid {
		s.UpdatedAt = r.UpdatedAt.Time
	}
	if r.UpdatedBy != nil {
		u := owner.UserID(*r.UpdatedBy)
		s.UpdatedBy = &u
	}
	return s, r.LLMAPIKeySealed, nil
}

func loadAll(q db.Query) (Stored, error) {
	s, sealed, err := load(q)
	if err != nil {
		return Stored{}, err
	}
	g, err := (placestore.Geocoding{}).Get()(q)
	if err != nil {
		return Stored{}, err
	}
	return Stored{Settings: s, Geocoding: g.Geocoding, Sealed: sealed}, nil
}

// Get reads the settings, the geocoding aggregate and the sealed key in one
// snapshot. The row is the seed while no PATCH has written one.
func (Settings) Get() db.Read[Stored] { return loadAll }

// RegistrationOpen reads whether the administrator opened registration.
func (Settings) RegistrationOpen() db.Read[bool] {
	return func(q db.Query) (bool, error) {
		s, _, err := load(q)
		return s.Registration.Open, err
	}
}

// TailscaleEnabled reads whether the administrator turned Tailscale on.
func (Settings) TailscaleEnabled() db.Read[bool] {
	return func(q db.Query) (bool, error) {
		s, _, err := load(q)
		return s.Tailscale.Enabled, err
	}
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// ErrKeyNotSealed is a patch that sets a key reaching the transaction without
// the sealed bytes: the caller seals before the transaction (DESIGN 6.2).
var ErrKeyNotSealed = errors.New("the patch sets an api key but no sealed key was given")

// Updated is what a PATCH left.
type Updated struct {
	Settings  settings.Settings
	Geocoding place.Geocoding
}

// Update is the PATCH, one transaction (the old UpdateSystemSettings; its
// geocoding half in one transaction with the row, :443-480): load the row and
// the aggregate, decide with settings.Apply, write the row stamped with the
// transaction's instant and the caller, and, when the geocoding block moved,
// write the aggregate and its follow-ups through placestore.SetGeocoding. A
// refusal rolls everything back. sc is the scope of the clusters the geocoding
// change moves: the administrator's.
//
// sealed is the patch's new API key already sealed by the caller, nil when the
// patch carries none: the body receives bytes, and opens no file and takes no
// lock (DESIGN D5, 6.2). It is written only when Apply decides the key is set.
func (Settings) Update(sc owner.Scope, by owner.UserID, p settings.Patch, sealed []byte) db.Write[Updated] {
	return func(tx db.Tx) (Updated, error) {
		cur, err := loadAll(tx)
		if err != nil {
			return Updated{}, err
		}
		who := by
		res, err := settings.Apply(cur.Settings, cur.Geocoding, p, tx.Now(), &who)
		if err != nil {
			return Updated{}, err
		}
		key := cur.Sealed
		switch res.Key {
		case settings.KeyKeep:
		case settings.KeyClear:
			key = nil
		case settings.KeySet:
			if len(sealed) == 0 {
				return Updated{}, ErrKeyNotSealed
			}
			key = sealed
		}
		if err := write(tx, res.Settings, key); err != nil {
			return Updated{}, err
		}
		geo := res.Geocoding
		if res.GeocodingChanged {
			set, err := placestore.SetGeocoding(sc, tx, res.Geocoding)
			if err != nil {
				return Updated{}, err
			}
			geo = set.Settings.Geocoding
		}
		return Updated{Settings: res.Settings, Geocoding: geo}, nil
	}
}

func write(tx db.Tx, s settings.Settings, sealed []byte) error {
	var by *int64
	if s.UpdatedBy != nil {
		v := int64(*s.UpdatedBy)
		by = &v
	}
	var key []byte // nil binds NULL, which the CHECK pairs with llm_api_key_configured = 0
	if len(sealed) > 0 {
		key = sealed
	}
	err := putSettings(tx, putSettingsParams{
		LLMAgentEnabled: b2i(s.LLM.AgentEnabled), LLMProvider: s.LLM.Provider, LLMModelName: s.LLM.ModelName,
		LLMBaseURL: s.LLM.BaseURL, LLMAPIKeySealed: key, LLMAPIKeyConfigured: b2i(s.LLM.KeyConfigured),
		MLSemanticEnabled: b2i(s.ML.SemanticEnabled), MLBioclipEnabled: b2i(s.ML.BioCLIPEnabled),
		MLOCREnabled: b2i(s.ML.OCREnabled), MLFaceEnabled: b2i(s.ML.FaceEnabled),
		MLVideoSemanticEnabled: b2i(s.ML.VideoSemanticEnabled), MLVideoMaxFrames: int64(s.ML.VideoMaxFrames),
		MLVideoLongThresholdSeconds: int64(s.ML.VideoLongThresholdSeconds), MLVideoSceneThreshold: s.ML.VideoSceneThreshold,
		BackupEnabled: b2i(s.Backup.Enabled), BackupIntervalHours: int64(s.Backup.IntervalHours),
		BackupKeepLast: int64(s.Backup.KeepLast), RegistrationOpen: b2i(s.Registration.Open),
		TailscaleEnabled: b2i(s.Tailscale.Enabled), UpdatedAt: db.TimeOf(s.UpdatedAt), UpdatedBy: by,
	})
	if err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	return nil
}
