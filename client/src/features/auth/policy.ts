// The Server's credential policy (server/internal/auth/policy.go) in words.
// The Server enforces it and answers a refusal with no reason, so the screens
// that choose a username or a password check it first and say what is wrong.
import { t } from "nsh/i18n";
import { effectiveLanguage } from "../../lib/preferences";

/** The Server counts a password's bytes, which is what its hash reads. */
function utf8Length(text: string): number {
  let bytes = 0;
  for (const character of text) {
    const code = character.codePointAt(0)!;
    bytes += code < 0x80 ? 1 : code < 0x800 ? 2 : code < 0x10000 ? 3 : 4;
  }
  return bytes;
}

/** What a new password still lacks, a sentence each; empty when the Server takes it. */
export function passwordProblem(password: string): string {
  const length = utf8Length(password);
  const problems: string[] = [];
  if (length < 10) problems.push(t("auth.policy.passwordTooShort"));
  if (length > 72) problems.push(t("auth.policy.passwordTooLong"));
  if (!/\p{Lu}/u.test(password)) problems.push(t("auth.policy.passwordNeedsUpper"));
  if (!/\p{Ll}/u.test(password)) problems.push(t("auth.policy.passwordNeedsLower"));
  if (!/\p{Nd}/u.test(password)) problems.push(t("auth.policy.passwordNeedsNumber"));
  return problems.join(effectiveLanguage() === "zh" ? "" : " ");
}

/** What is wrong with a new username; empty when the Server takes its form. */
export function usernameProblem(username: string): string {
  if (username.length < 3 || username.length > 32) return t("auth.policy.usernameLength");
  if (!/^[a-z]/.test(username)) return t("auth.policy.usernameStart");
  if (!/^[a-z0-9._-]+$/.test(username)) return t("auth.policy.usernameCharacters");
  return /[._-]([._-]|$)/.test(username) ? t("auth.policy.usernameSeparators") : "";
}
