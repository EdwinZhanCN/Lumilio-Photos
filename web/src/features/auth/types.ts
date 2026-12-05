import type { components } from "@/lib/http-commons/schema.d.ts";

type Schemas = components["schemas"];

export type User = Schemas["UserDTO"];
export type AuthResponse = Schemas["AuthResponseDTO"];
export type LoginRequest = Schemas["LoginRequestDTO"];
export type LoginOptionsRequest = Schemas["LoginOptionsRequestDTO"];
export type LoginOptionsResponse = Schemas["LoginOptionsResponseDTO"];
export type BrowserCapabilities = Schemas["BrowserCapabilitiesDTO"];
export type MFAStatus = Schemas["MFAStatusDTO"];
export type TOTPSetupResponse = Schemas["TOTPSetupResponseDTO"];
export type RecoveryCodesResponse = Schemas["RecoveryCodesResponseDTO"];
export type VerifyMFARequest = Schemas["VerifyMFARequestDTO"];
export type RegistrationStartRequest = Schemas["RegistrationStartRequestDTO"];
export type PasskeyOptionsRequest = Schemas["PasskeyOptionsRequestDTO"];
export type PasskeyOptionsResponse = Schemas["PasskeyOptionsResponseDTO"];
export type PasskeyVerifyRequest = Schemas["PasskeyVerifyRequestDTO"];
export type PasskeyCredentialSummary = Schemas["PasskeyCredentialSummaryDTO"];
export type PasskeyListResponse = Schemas["PasskeyListResponseDTO"];
export type ChangePasswordRequest = Schemas["ChangePasswordRequestDTO"];
export type ResetAccessResponse = Schemas["ResetAccessResponseDTO"];

export type MFAMethod = "totp" | "recovery_code";

export type LoginResult =
  | { status: "authenticated" }
  | {
      status: "password_change_required";
      challenge: {
        user: User | null;
        passwordChangeToken: string;
      };
    }
  | {
      status: "mfa_required";
      challenge: {
        user: User | null;
        mfaToken: string;
        mfaMethods: MFAMethod[];
      };
    };

export interface AuthState {
  user: User | null;
  isAuthenticated: boolean;
  isLoading: boolean;
  error: string | null;
}

export type AuthAction =
  | { type: "AUTH_START" }
  | { type: "AUTH_IDLE" }
  | { type: "AUTH_SUCCESS"; payload: User }
  | { type: "AUTH_FAILURE"; payload: string }
  | { type: "LOGOUT" }
  | { type: "SET_USER"; payload: User | null };
