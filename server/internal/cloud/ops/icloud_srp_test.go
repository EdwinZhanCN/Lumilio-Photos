package ops

import (
	"crypto/sha256"
	"encoding/hex"
	"math/big"
	"testing"
)

// The vectors are the old client's own (legacy: icloud/auth_srp_test.go), whose
// expected values came out of its code: the port must compute the same bytes or
// Apple refuses the sign-in.

func TestSRPComputeK(t *testing.T) {
	if got, want := hex.EncodeToString(srpK.Bytes()), "05b9e8ef059c6b32ea59fc1d322d37f04aa30bae5aa9003b8321e21ddb04e300"; got != want {
		t.Errorf("k = %s, want %s", got, want)
	}
}

func TestSRPComputeX(t *testing.T) {
	salt := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
	x := srpComputeX(salt, []byte("test_derived_password_32_bytes!!"))
	if got, want := hex.EncodeToString(padTo(x.Bytes(), 32)), "038334a732f9f02976134d9ff8c2f68c7d203785eba3d6fb91749352d7141ffd"; got != want {
		t.Errorf("x = %s, want %s", got, want)
	}
}

func TestSRPHNxorHg(t *testing.T) {
	nBytes := srpN.Bytes()
	hN := sha256.Sum256(nBytes)
	hG := sha256.Sum256(padTo(srpG.Bytes(), len(nBytes)))
	x := make([]byte, 32)
	for i := range x {
		x[i] = hN[i] ^ hG[i]
	}
	if got, want := hex.EncodeToString(x), "a2b80ee3d957ede6b072f76f67415f3d1a7158bb8f0e765e34d87844031acc9c"; got != want {
		t.Errorf("H(N) xor H(g) = %s, want %s", got, want)
	}
}

func srpVectorKeys() (a, pubA, pubB *big.Int) {
	hexA := ""
	for i := 0; i < 32; i++ {
		hexA += "1234567890abcdef"
	}
	a, _ = new(big.Int).SetString(hexA, 16)
	return a, new(big.Int).Exp(srpG, a, srpN), new(big.Int).Exp(srpG, big.NewInt(42), srpN)
}

func TestSRPComputeU(t *testing.T) {
	_, pubA, pubB := srpVectorKeys()
	if got, want := hex.EncodeToString(srpComputeU(pubA, pubB).Bytes()), "f6a777afb8963b4af2001cc254190286db6db510e98a9bcbba161a6ffb8f530d"; got != want {
		t.Errorf("u = %s, want %s", got, want)
	}
}

func TestSRPDerivePassword(t *testing.T) {
	salt, _ := hex.DecodeString("aabbccdd")
	cases := []struct{ protocol, derived, x string }{
		{"s2k_fo", "df8070ac89e2f3d00113b10571052e55c25f93f90bb963aba5ecf33ee908f2ba", "19fa046ba0410b4eaad5e3c162b418a790589091c3b6787d3951b3b0faecda77"},
		{"s2k", "841605beabadd02590085d9679354380275d3cc7120cbd2607d03d3df37e8950", "a5feba245cfdf5c17a0b8ce00a4fc7fb0b5ae1dff38122abbd88fcd64fd3311a"},
	}
	for _, c := range cases {
		got := srpDerivePassword("mypassword123", salt, 20000, c.protocol)
		if hex.EncodeToString(got) != c.derived {
			t.Errorf("%s derived = %x", c.protocol, got)
		}
		if x := hex.EncodeToString(padTo(srpComputeX(salt, got).Bytes(), 32)); x != c.x {
			t.Errorf("%s x = %s, want %s", c.protocol, x, c.x)
		}
	}
}

func TestSRPFullFlow(t *testing.T) {
	a, pubA, pubB := srpVectorKeys()
	salt := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
	u := srpComputeU(pubA, pubB)
	x := srpComputeX(salt, []byte("test_derived_password_32_bytes!!"))
	key := srpSessionKey(srpComputeClientSession(a, pubB, x, u))
	if got, want := hex.EncodeToString(key), "e3ff93b7441e52dfe2cf5a688635e3840392384a9c195139e410bb0b156e190a"; got != want {
		t.Errorf("K = %s, want %s", got, want)
	}
	m1 := srpComputeM1(pubA, pubB, key, "testuser", salt)
	if got, want := hex.EncodeToString(m1), "2f7688aa2575033ff4b814c653664530e7f27ee86f727b8e29ffeedbbc583b3b"; got != want {
		t.Errorf("M1 = %s, want %s", got, want)
	}
	if got, want := hex.EncodeToString(srpComputeHAMK(pubA, m1, key)), "c26647c64b59ffd995ac76dfa497868cb14f0cd9b6af95719c9457c4c498b716"; got != want {
		t.Errorf("H_AMK = %s, want %s", got, want)
	}
}
