package auth

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine user-account (DESIGN 5.3): the cells of
// migration/design/machines/user-account.md, checked cell by cell by tabletest.Conform.

// AcctState is a state of user-account; its text is the row label of the machine file.
type AcctState string

// AcctEvent is an event of user-account; its text is the column of the machine file.
type AcctEvent string

// States of user-account.
const (
	AcctNone             AcctState = "(none)"
	AcctActive           AcctState = "active"
	AcctActivePwchange   AcctState = "active_pwchange"
	AcctDisabled         AcctState = "disabled"
	AcctDisabledPwchange AcctState = "disabled_pwchange"
)

// Events of user-account.
const (
	AcctAdminDisable                AcctEvent = "AdminDisable"
	AcctAdminDisableLastActiveAdmin AcctEvent = "AdminDisableLastActiveAdmin"
	AcctAdminEnable                 AcctEvent = "AdminEnable"
	AcctResetAccess                 AcctEvent = "ResetAccess"
	AcctBreakGlassReset             AcctEvent = "BreakGlassReset"
	AcctLogin                       AcctEvent = "Login"
	AcctOwnPasswordChange           AcctEvent = "OwnPasswordChange"
	AcctCompletePasswordChange      AcctEvent = "CompletePasswordChange"
	AcctDeleteUser                  AcctEvent = "DeleteUser"
	AcctRegister                    AcctEvent = "Register"
)

var acctStates = []AcctState{AcctNone, AcctActive, AcctActivePwchange, AcctDisabled, AcctDisabledPwchange}
var acctEvents = []AcctEvent{AcctAdminDisable, AcctAdminDisableLastActiveAdmin, AcctAdminEnable, AcctResetAccess, AcctBreakGlassReset, AcctLogin, AcctOwnPasswordChange, AcctCompletePasswordChange, AcctDeleteUser, AcctRegister}

// AcctTable is migration/design/machines/user-account.md.
var AcctTable = table.New("user-account", acctStates, acctEvents,
	// (none)
	table.Refuse[AcctState, AcctEvent](AcctNone, AcctAdminDisable, "ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrUserNotFound: the target id names no row"),
	table.Refuse[AcctState, AcctEvent](AcctNone, AcctAdminDisableLastActiveAdmin, "ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrUserNotFound: the target id names no row"),
	table.Refuse[AcctState, AcctEvent](AcctNone, AcctAdminEnable, "ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrUserNotFound: the target id names no row"),
	table.Refuse[AcctState, AcctEvent](AcctNone, AcctResetAccess, "ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrUserNotFound: the target id names no row"),
	table.Refuse[AcctState, AcctEvent](AcctNone, AcctBreakGlassReset, "ErrUserNotFound: the named user, or with no name an active admin, has no row"),
	table.Refuse[AcctState, AcctEvent](AcctNone, AcctLogin, "ErrUserNotFound: no row has the username"),
	table.Refuse[AcctState, AcctEvent](AcctNone, AcctOwnPasswordChange, "ErrUserNotFound"),
	table.Refuse[AcctState, AcctEvent](AcctNone, AcctCompletePasswordChange, "ErrInvalidPasswordChangeToken: the update matches no row"),
	table.Refuse[AcctState, AcctEvent](AcctNone, AcctDeleteUser, "not-applicable"),
	table.Go(AcctNone, AcctRegister, AcctActive).OrRefuse("ErrRegistrationClosed: a public registration while it is closed ; ErrUserAlreadyExists: a row has the username"),
	// active
	table.Go(AcctActive, AcctAdminDisable, AcctDisabled).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrInvalidUsernameFormat ; ErrInvalidDisplayName ; ErrInvalidAvatarAsset ; ErrUserAlreadyExists"),
	table.Refuse[AcctState, AcctEvent](AcctActive, AcctAdminDisableLastActiveAdmin, "ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrInvalidUsernameFormat ; ErrInvalidDisplayName ; ErrInvalidAvatarAsset ; ErrUserAlreadyExists ; ErrCannotDisableLastAdmin"),
	table.Go(AcctActive, AcctAdminEnable, AcctActive).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrInvalidUsernameFormat ; ErrInvalidDisplayName ; ErrInvalidAvatarAsset ; ErrUserAlreadyExists"),
	table.Go(AcctActive, AcctResetAccess, AcctActivePwchange).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions"),
	table.Go(AcctActive, AcctBreakGlassReset, AcctActivePwchange).OrRefuse("ErrBreakGlassTargetInvalid: the named user is not an admin"),
	table.Go(AcctActive, AcctLogin, AcctActive),
	table.Go(AcctActive, AcctOwnPasswordChange, AcctActive).OrRefuse("ErrInvalidCurrentSecret"),
	table.Refuse[AcctState, AcctEvent](AcctActive, AcctCompletePasswordChange, "ErrInvalidPasswordChangeToken: AND password_change_required "),
	table.Refuse[AcctState, AcctEvent](AcctActive, AcctDeleteUser, "not-applicable"),
	table.Refuse[AcctState, AcctEvent](AcctActive, AcctRegister, "ErrUserAlreadyExists: this row has the username"),
	// active_pwchange
	table.Go(AcctActivePwchange, AcctAdminDisable, AcctDisabledPwchange).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrInvalidUsernameFormat ; ErrInvalidDisplayName ; ErrInvalidAvatarAsset ; ErrUserAlreadyExists"),
	table.Refuse[AcctState, AcctEvent](AcctActivePwchange, AcctAdminDisableLastActiveAdmin, "ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrInvalidUsernameFormat ; ErrInvalidDisplayName ; ErrInvalidAvatarAsset ; ErrUserAlreadyExists ; ErrCannotDisableLastAdmin"),
	table.Go(AcctActivePwchange, AcctAdminEnable, AcctActivePwchange).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrInvalidUsernameFormat ; ErrInvalidDisplayName ; ErrInvalidAvatarAsset ; ErrUserAlreadyExists"),
	table.Go(AcctActivePwchange, AcctResetAccess, AcctActivePwchange).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions"),
	table.Go(AcctActivePwchange, AcctBreakGlassReset, AcctActivePwchange).OrRefuse("ErrBreakGlassTargetInvalid: the named user is not an admin"),
	table.Go(AcctActivePwchange, AcctLogin, AcctActivePwchange),
	table.Refuse[AcctState, AcctEvent](AcctActivePwchange, AcctOwnPasswordChange, "access tokens of a flagged user are invalid so the Auth guar"),
	table.Go(AcctActivePwchange, AcctCompletePasswordChange, AcctActive).OrRefuse("ErrInvalidPasswordChangeToken"),
	table.Refuse[AcctState, AcctEvent](AcctActivePwchange, AcctDeleteUser, "not-applicable"),
	table.Refuse[AcctState, AcctEvent](AcctActivePwchange, AcctRegister, "ErrUserAlreadyExists: this row has the username"),
	// disabled
	table.Go(AcctDisabled, AcctAdminDisable, AcctDisabled).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrInvalidUsernameFormat ; ErrInvalidDisplayName ; ErrInvalidAvatarAsset ; ErrUserAlreadyExists"),
	table.Go(AcctDisabled, AcctAdminDisableLastActiveAdmin, AcctDisabled),
	table.Go(AcctDisabled, AcctAdminEnable, AcctActive).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrInvalidUsernameFormat ; ErrInvalidDisplayName ; ErrInvalidAvatarAsset ; ErrUserAlreadyExists"),
	table.Go(AcctDisabled, AcctResetAccess, AcctDisabledPwchange).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions"),
	table.Refuse[AcctState, AcctEvent](AcctDisabled, AcctBreakGlassReset, "ErrBreakGlassTargetInvalid: !IsAdminRole(found.Role) \\/\\/ "),
	table.Refuse[AcctState, AcctEvent](AcctDisabled, AcctLogin, "ErrUserNotFound -> auth/invalid-credentials"),
	table.Refuse[AcctState, AcctEvent](AcctDisabled, AcctOwnPasswordChange, "Auth guard: !user.IsActive"),
	table.Refuse[AcctState, AcctEvent](AcctDisabled, AcctCompletePasswordChange, "flag 0"),
	table.Refuse[AcctState, AcctEvent](AcctDisabled, AcctDeleteUser, "not-applicable"),
	table.Refuse[AcctState, AcctEvent](AcctDisabled, AcctRegister, "ErrUserAlreadyExists: this row has the username"),
	// disabled_pwchange
	table.Go(AcctDisabledPwchange, AcctAdminDisable, AcctDisabledPwchange).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrInvalidUsernameFormat ; ErrInvalidDisplayName ; ErrInvalidAvatarAsset ; ErrUserAlreadyExists"),
	table.Go(AcctDisabledPwchange, AcctAdminDisableLastActiveAdmin, AcctDisabledPwchange),
	table.Go(AcctDisabledPwchange, AcctAdminEnable, AcctActivePwchange).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions ; ErrInvalidUsernameFormat ; ErrInvalidDisplayName ; ErrInvalidAvatarAsset ; ErrUserAlreadyExists"),
	table.Go(AcctDisabledPwchange, AcctResetAccess, AcctDisabledPwchange).OrRefuse("ErrUserNotFound: no actor row ; ErrInsufficientPermissions"),
	table.Refuse[AcctState, AcctEvent](AcctDisabledPwchange, AcctBreakGlassReset, "ErrBreakGlassTargetInvalid"),
	table.Refuse[AcctState, AcctEvent](AcctDisabledPwchange, AcctLogin, "ErrUserNotFound"),
	table.Refuse[AcctState, AcctEvent](AcctDisabledPwchange, AcctOwnPasswordChange, "service.go:408-410"),
	table.Refuse[AcctState, AcctEvent](AcctDisabledPwchange, AcctCompletePasswordChange, "ErrInvalidPasswordChangeToken"),
	table.Refuse[AcctState, AcctEvent](AcctDisabledPwchange, AcctDeleteUser, "not-applicable"),
	table.Refuse[AcctState, AcctEvent](AcctDisabledPwchange, AcctRegister, "ErrUserAlreadyExists: this row has the username"),
)
