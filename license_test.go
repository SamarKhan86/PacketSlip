package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestNormalizeLicenseKey(t *testing.T) {
	got, ok := normalizeLicenseKey("  pslp 2345-6789 abcd-efgh ")
	if !ok || got != "PSLP-2345-6789-ABCD-EFGH" {
		t.Fatalf("unexpected normalize result: %q, %v", got, ok)
	}
	if _, ok := normalizeLicenseKey("PSLP-0000-1111-IIII-OOOO"); ok {
		t.Fatalf("expected invalid alphabet chars to fail")
	}
	if _, ok := normalizeLicenseKey("PSLP-2345"); ok {
		t.Fatalf("expected short key to fail")
	}
}

func TestVerifyLicenseTokenRejectsTampering(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = pub
	payload := licensePayload{
		V:        1,
		Key:      "PSLP-2345-6789-ABCD-EFGH",
		Platform: "windows",
		Device:   "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Iat:      1796400000,
	}
	raw, _ := json.Marshal(payload)
	pB64 := base64.RawURLEncoding.EncodeToString(raw)
	sig := ed25519.Sign(priv, []byte(pB64))
	wrongKeyToken := pB64 + "." + base64.RawURLEncoding.EncodeToString(sig)
	if _, err := verifyLicenseToken(wrongKeyToken, "windows", payload.Device); err == nil {
		t.Fatalf("expected token signed with wrong key to be rejected")
	}
}
