package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	licensePublicKeyHex = "1e2d149a6782fd0bbac0e0946bb648dc9846d6e8d6db2849754de299d896a2e8"
	licenseActivateURL  = "https://packetslip.pages.dev/api/activate"
	licenseKeyAlphabet  = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
)

type licensePayload struct {
	V        int    `json:"v"`
	Key      string `json:"key"`
	Platform string `json:"platform"`
	Device   string `json:"device"`
	Iat      int64  `json:"iat"`
}

func licensePublicKey() ed25519.PublicKey {
	b, err := hex.DecodeString(licensePublicKeyHex)
	if err != nil || len(b) != ed25519.PublicKeySize {
		panic("invalid embedded license public key")
	}
	return ed25519.PublicKey(b)
}

func normalizeLicenseKey(raw string) (string, bool) {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	cleaned = strings.NewReplacer("-", "", " ", "", "\t", "", "\r", "", "\n", "").Replace(cleaned)
	body := strings.TrimPrefix(cleaned, "PSLP")
	if len(body) != 16 {
		return "", false
	}
	for i := 0; i < len(body); i++ {
		if !strings.ContainsRune(licenseKeyAlphabet, rune(body[i])) {
			return "", false
		}
	}
	return fmt.Sprintf("PSLP-%s-%s-%s-%s", body[0:4], body[4:8], body[8:12], body[12:16]), true
}

func verifyAndroidLicenseToken(token, expectedDevice string) (*licensePayload, error) {
	token = strings.TrimSpace(token)
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, errors.New("malformed license token")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, errors.New("invalid signature encoding")
	}
	if !ed25519.Verify(licensePublicKey(), []byte(parts[0]), sig) {
		return nil, errors.New("signature verification failed")
	}
	rawPayload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("invalid payload encoding")
	}
	var payload licensePayload
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return nil, errors.New("invalid payload")
	}
	if payload.V != 1 || payload.Platform != "android" {
		return nil, errors.New("license platform mismatch")
	}
	if expectedDevice == "" || payload.Device != expectedDevice {
		return nil, errors.New("license device mismatch")
	}
	if _, ok := normalizeLicenseKey(payload.Key); !ok {
		return nil, errors.New("invalid key in token")
	}
	return &payload, nil
}

func activateAndroidLicense(ctx context.Context, rawKey, device string) (string, *licensePayload, error) {
	key, ok := normalizeLicenseKey(rawKey)
	if !ok {
		return "", nil, errors.New("Enter a valid key (PSLP-XXXX-XXXX-XXXX-XXXX).")
	}
	reqBody, err := json.Marshal(map[string]string{
		"key":      key,
		"platform": "android",
		"device":   device,
	})
	if err != nil {
		return "", nil, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, licenseActivateURL, bytes.NewReader(reqBody))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PacketSlip-Android/1.0")

	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return "", nil, errors.New("Could not reach activation server. Check your internet connection and retry.")
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	var apiResp struct {
		OK    bool   `json:"ok"`
		Token string `json:"token"`
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &apiResp)

	if resp.StatusCode != http.StatusOK || !apiResp.OK || apiResp.Token == "" {
		if apiResp.Error != "" {
			return "", nil, errors.New(apiResp.Error)
		}
		return "", nil, fmt.Errorf("Activation failed (HTTP %d).", resp.StatusCode)
	}

	payload, err := verifyAndroidLicenseToken(apiResp.Token, device)
	if err != nil {
		return "", nil, errors.New("Activation response failed signature verification.")
	}
	return apiResp.Token, payload, nil
}
