// Package system is the instance capability: runtime settings, first-run
// setup and the bootstrap phase, and catalog backups.
//
// [SettingsService] (built by [NewSettingsService]) owns the runtime-mutable
// settings stored in the catalog: it seeds them from the program-fixed
// defaults ([SettingsService.EnsureInitialized]), answers the administrator's
// view ([Settings]), and applies partial updates ([UpdateSettingsInput]),
// failing with [ErrInvalidSettings] when a value is invalid. The LLM API key
// is encrypted with a key derived from the configured secret key file before
// it is stored; the administrator's view only says whether one is
// configured. A geocoding change resets the affected location clusters in the
// same catalog transaction; places reads the stored geocoding settings from
// the settings row inside its own transactions.
//
// [BootstrapService] (built by [NewBootstrapService] or
// [NewBootstrapServiceWithReader]) is the single source of truth for the
// first-run phase ([BootstrapPhaseFresh] through [BootstrapPhaseReady]). Only
// [BootstrapService.Reconcile] persists a phase; request paths trust the
// terminal cached value and otherwise derive the phase through the
// query-only reader. [SetupService] (built by [NewSetupService]) answers the
// public, phase-only [SetupStatus] and the administrator's
// [SetupPrimaryTarget] review of the Primary Repository.
//
// [BackupService] (built by [NewBackupService]) lists and deletes verified
// SQLite snapshots ([BackupEntry]), requests one now through the catalog
// ([BackupService.TriggerNow]), and stages a restore ([RestoreOperation]);
// routine snapshots are taken by the River scheduler.
package system
