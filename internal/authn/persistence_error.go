package authn

// PersistenceOutcome distinguishes applied session changes even when a
// remaining write, directory sync or Keychain cleanup fails (ADR 0005).
type PersistenceOutcome string

const (
	InstallCredentialsIncomplete PersistenceOutcome = "install_credentials_incomplete"
	InstallMetadataFailed        PersistenceOutcome = "install_metadata_failed"
	InstallDurabilityUncertain   PersistenceOutcome = "install_durability_uncertain"
	InstallCleanupFailed         PersistenceOutcome = "install_cleanup_failed"
	RefreshCredentialsIncomplete PersistenceOutcome = "refresh_credentials_incomplete"
	RefreshMetadataFailed        PersistenceOutcome = "refresh_metadata_failed"
	RefreshDurabilityUncertain   PersistenceOutcome = "refresh_durability_uncertain"
	LogoutDurabilityUncertain    PersistenceOutcome = "logout_durability_uncertain"
	LogoutCleanupFailed          PersistenceOutcome = "logout_cleanup_failed"
)

// PartialPersistenceError means credentials changed or logout took effect.
// Callers can inspect Outcome without parsing user-facing diagnostics.
type PartialPersistenceError struct {
	Outcome          PersistenceOutcome
	Err              error
	profileUnchanged bool
}

func (e *PartialPersistenceError) Unwrap() error { return e.Err }

func (e *PartialPersistenceError) Error() string {
	var message string
	switch e.Outcome {
	case InstallCredentialsIncomplete:
		message = "API session replacement incomplete after saving or clearing the refresh token"
	case RefreshCredentialsIncomplete:
		message = "API session rotation incomplete after saving or clearing the refresh token"
	case InstallMetadataFailed:
		if e.profileUnchanged {
			message = "shared credentials changed, but this profile could not save the new session"
		} else {
			message = "API session installed, but active session metadata could not be updated"
		}
	case InstallDurabilityUncertain:
		message = "API session installed, but config durability could not be confirmed"
	case InstallCleanupFailed:
		message = "API session installed, but old Keychain cleanup failed"
	case RefreshDurabilityUncertain:
		message = "refreshed tokens and session metadata were saved, but config durability could not be confirmed"
	case RefreshMetadataFailed:
		message = "refreshed tokens were saved, but session metadata could not be updated"
	case LogoutDurabilityUncertain:
		message = "logged out, but config durability could not be confirmed"
	case LogoutCleanupFailed:
		message = "logged out, but Keychain cleanup failed"
	default:
		message = "incomplete session persistence"
	}
	return message + ": " + e.Err.Error()
}
