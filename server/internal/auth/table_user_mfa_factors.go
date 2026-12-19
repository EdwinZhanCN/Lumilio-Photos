package auth

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine user-mfa-factors (DESIGN 5.3): the cells of
// migration/design/machines/user-mfa-factors.md, checked cell by cell by tabletest.Conform.

// FacState is a state of user-mfa-factors; its text is the row label of the machine file.
type FacState string

// FacEvent is an event of user-mfa-factors; its text is the column of the machine file.
type FacEvent string

// States of user-mfa-factors.
const (
	FacNone         FacState = "none"
	FacTotp         FacState = "totp"
	FacTotpPasskeys FacState = "totp_passkeys"
)

// Events of user-mfa-factors.
const (
	FacEnableTOTP           FacEvent = "EnableTOTP"
	FacDisableTOTP          FacEvent = "DisableTOTP"
	FacRegenerateRecovery   FacEvent = "RegenerateRecovery"
	FacAddPasskey           FacEvent = "AddPasskey"
	FacDeleteNonLastPasskey FacEvent = "DeleteNonLastPasskey"
	FacDeleteLastPasskey    FacEvent = "DeleteLastPasskey"
	FacResetFactors         FacEvent = "ResetFactors"
	FacTotpCodeAccepted     FacEvent = "TotpCodeAccepted"
	FacTotpCodeReplayed     FacEvent = "TotpCodeReplayed"
	FacTotpCodeWrong        FacEvent = "TotpCodeWrong"
	FacPasskeyLoginAccepted FacEvent = "PasskeyLoginAccepted"
	FacServerRestart        FacEvent = "ServerRestart"
)

var facStates = []FacState{FacNone, FacTotp, FacTotpPasskeys}
var facEvents = []FacEvent{FacEnableTOTP, FacDisableTOTP, FacRegenerateRecovery, FacAddPasskey, FacDeleteNonLastPasskey, FacDeleteLastPasskey, FacResetFactors, FacTotpCodeAccepted, FacTotpCodeReplayed, FacTotpCodeWrong, FacPasskeyLoginAccepted, FacServerRestart}

// FacTable is migration/design/machines/user-mfa-factors.md.
var FacTable = table.New("user-mfa-factors", facStates, facEvents,
	// none
	table.Go(FacNone, FacEnableTOTP, FacTotp),
	table.Refuse[FacState, FacEvent](FacNone, FacDisableTOTP, "ErrMFANotEnabled"),
	table.Refuse[FacState, FacEvent](FacNone, FacRegenerateRecovery, "ErrMFANotEnabled"),
	table.Refuse[FacState, FacEvent](FacNone, FacAddPasskey, "ErrTOTPRequiredForPasskey at begin"),
	table.Refuse[FacState, FacEvent](FacNone, FacDeleteNonLastPasskey, "ErrPasskeyNotConfigured: !status.TOTPEnabled \\/\\/ status.P"),
	table.Refuse[FacState, FacEvent](FacNone, FacDeleteLastPasskey, "ErrPasskeyNotConfigured"),
	table.Go(FacNone, FacResetFactors, FacNone),
	table.Refuse[FacState, FacEvent](FacNone, FacTotpCodeAccepted, "ErrMFANotEnabled: no credential row"),
	table.Refuse[FacState, FacEvent](FacNone, FacTotpCodeReplayed, "ErrMFANotEnabled"),
	table.Refuse[FacState, FacEvent](FacNone, FacTotpCodeWrong, "ErrMFANotEnabled: no credential row; the lookup comes before the code"),
	table.Refuse[FacState, FacEvent](FacNone, FacPasskeyLoginAccepted, "ErrPasskeyNotConfigured"),
	table.Go(FacNone, FacServerRestart, FacNone),
	// totp
	table.Go(FacTotp, FacEnableTOTP, FacTotp),
	table.Go(FacTotp, FacDisableTOTP, FacNone),
	table.Go(FacTotp, FacRegenerateRecovery, FacTotp),
	table.Go(FacTotp, FacAddPasskey, FacTotpPasskeys),
	table.Refuse[FacState, FacEvent](FacTotp, FacDeleteNonLastPasskey, "ErrPasskeyNotConfigured: count 0"),
	table.Refuse[FacState, FacEvent](FacTotp, FacDeleteLastPasskey, "ErrPasskeyNotConfigured: count 0"),
	table.Go(FacTotp, FacResetFactors, FacNone),
	table.Go(FacTotp, FacTotpCodeAccepted, FacTotp),
	table.Refuse[FacState, FacEvent](FacTotp, FacTotpCodeReplayed, "UseTOTPCode affects 0 rows -> ErrInvalidMFACode"),
	table.Refuse[FacState, FacEvent](FacTotp, FacTotpCodeWrong, "ErrInvalidMFACode: the code matches no step of the window; nothing written, last_used_counter unchanged"),
	table.Refuse[FacState, FacEvent](FacTotp, FacPasskeyLoginAccepted, "ErrPasskeyNotConfigured: status.PasskeyCount == 0"),
	table.Go(FacTotp, FacServerRestart, FacTotp),
	// totp_passkeys
	table.Go(FacTotpPasskeys, FacEnableTOTP, FacTotpPasskeys),
	table.Go(FacTotpPasskeys, FacDisableTOTP, FacNone),
	table.Go(FacTotpPasskeys, FacRegenerateRecovery, FacTotpPasskeys),
	table.Go(FacTotpPasskeys, FacAddPasskey, FacTotpPasskeys),
	table.Go(FacTotpPasskeys, FacDeleteNonLastPasskey, FacTotpPasskeys).OrRefuse("ErrPasskeyCredentialNotFound"),
	table.Go(FacTotpPasskeys, FacDeleteLastPasskey, FacTotp).OrRefuse("ErrPasskeyCredentialNotFound"),
	table.Go(FacTotpPasskeys, FacResetFactors, FacNone),
	table.Go(FacTotpPasskeys, FacTotpCodeAccepted, FacTotpPasskeys),
	table.Refuse[FacState, FacEvent](FacTotpPasskeys, FacTotpCodeReplayed, "ErrInvalidMFACode"),
	table.Refuse[FacState, FacEvent](FacTotpPasskeys, FacTotpCodeWrong, "ErrInvalidMFACode: the code matches no step of the window; nothing written, last_used_counter unchanged"),
	table.Go(FacTotpPasskeys, FacPasskeyLoginAccepted, FacTotpPasskeys),
	table.Go(FacTotpPasskeys, FacServerRestart, FacTotpPasskeys),
)
