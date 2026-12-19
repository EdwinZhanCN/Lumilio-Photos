// Ephemeral, loopback-only fixture for the Chromium virtual authenticator.
export function createHost() {
  let credential;
  return {
    async call(name) {
      const active = navigator.userActivation.isActive;
      const challenge = crypto.getRandomValues(new Uint8Array(32));
      if (name === "passkeys.register") {
        credential = await navigator.credentials.create({
          publicKey: {
            challenge,
            rp: { name: "Lumilio probe" },
            user: { id: crypto.getRandomValues(new Uint8Array(16)), name: "probe", displayName: "Probe" },
            pubKeyCredParams: [{ type: "public-key", alg: -7 }],
            authenticatorSelection: { residentKey: "required", userVerification: "required" },
            timeout: 15000,
          },
        });
        const conditional = await PublicKeyCredential.isConditionalMediationAvailable();
        return `Registered active=${active} conditional=${conditional}`;
      }
      if (name !== "passkeys.authenticate" || !credential) throw new Error("Registration required");
      const assertion = await navigator.credentials.get({
        publicKey: {
          challenge,
          userVerification: "required",
          allowCredentials: [{ type: "public-key", id: credential.rawId }],
          timeout: 15000,
        },
      });
      if (assertion.id !== credential.id) throw new Error("Unexpected credential");
      const client = JSON.parse(new TextDecoder().decode(assertion.response.clientDataJSON));
      if (client.type !== "webauthn.get" || client.origin !== location.origin ||
          client.challenge !== challenge.toBase64({ alphabet: "base64url", omitPadding: true })) {
        throw new Error("Unexpected assertion");
      }
      return `Signed in active=${active}`;
    },
  };
}
