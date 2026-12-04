package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/blake2s"
	"golang.org/x/crypto/chacha20poly1305"
)

const (
	warpServerPubKey = "bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo="
	warpRegURL       = "https://api.cloudflareclient.com/v0a2158/reg"
	wgConstruction   = "Noise_IKpsk2_25519_ChaChaPoly_BLAKE2s"
	wgIdentifier     = "WireGuard v1 zx2c4 Jason@zx2c4.com"
	wgLabelMAC1      = "mac1----"
)

var warpScanPorts = []int{
	8886, 4177, 8854, 7559, 4500, 2408,
	854, 859, 864, 878, 880, 890, 891, 894, 903, 908,
	928, 934, 939, 942, 943, 945, 946, 955, 968, 987, 988,
	1002, 1010, 1014, 1018, 1070, 1074, 1180, 1387, 1701, 1843,
	2371, 2506, 3138, 3476, 3581, 3854, 4198, 4233, 5279, 5956,
	7103, 7152, 7156, 7281, 8319, 8742,
}

type warpIdentity struct {
	PrivateKey string `json:"private_key"`
	PublicKey  string `json:"public_key"`
	AddressV4  string `json:"address_v4"`
	AddressV6  string `json:"address_v6,omitempty"`
}

type warpEndpointResult struct {
	Endpoint string
	RTT      time.Duration
}

func registerWarpIdentity(ctx context.Context) (warpIdentity, bool, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return warpIdentity{}, false, err
	}
	privB64 := base64.StdEncoding.EncodeToString(priv.Bytes())
	pubB64 := base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes())

	payload := map[string]string{
		"key":        pubB64,
		"install_id": "",
		"fcm_token":  "",
		"tos":        time.Now().UTC().Format(time.RFC3339Nano),
		"model":      "Android",
		"type":       "Android",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return warpIdentity{}, false, err
	}

	rctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(rctx, http.MethodPost, warpRegURL, bytes.NewReader(body))
	if err != nil {
		return warpIdentity{}, false, err
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("User-Agent", "okhttp/3.12.1")

	tr := &http.Transport{
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		Timeout:   10 * time.Second,
	}
	resp, err := client.Do(req)
	if err != nil {
		// Network-level failure usually means registration is blocked on restricted Wi-Fi.
		return warpIdentity{}, true, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return warpIdentity{}, false, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return warpIdentity{}, false, fmt.Errorf("registration returned HTTP %d", resp.StatusCode)
	}

	addrV4 := "172.16.0.2/32"
	addrV6 := ""
	var regResp struct {
		Config struct {
			Interface struct {
				Addresses struct {
					V4 string `json:"v4"`
					V6 string `json:"v6"`
				} `json:"addresses"`
			} `json:"interface"`
		} `json:"config"`
	}
	if err := json.Unmarshal(respBytes, &regResp); err == nil {
		if regResp.Config.Interface.Addresses.V4 != "" {
			addrV4 = strings.TrimSpace(regResp.Config.Interface.Addresses.V4)
			if !strings.Contains(addrV4, "/") {
				addrV4 += "/32"
			}
		}
		if regResp.Config.Interface.Addresses.V6 != "" {
			addrV6 = strings.TrimSpace(regResp.Config.Interface.Addresses.V6)
			if !strings.Contains(addrV6, "/") {
				addrV6 += "/128"
			}
		}
	}

	return warpIdentity{
		PrivateKey: privB64,
		PublicKey:  pubB64,
		AddressV4:  addrV4,
		AddressV6:  addrV6,
	}, false, nil
}

func blake2sHash(parts ...[]byte) [32]byte {
	h, _ := blake2s.New256(nil)
	for _, p := range parts {
		h.Write(p)
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func hmacBlake2s(key, data []byte) [32]byte {
	var k [64]byte
	if len(key) > 64 {
		sum := blake2sHash(key)
		copy(k[:], sum[:])
	} else {
		copy(k[:], key)
	}
	var ipad, opad [64]byte
	for i := 0; i < 64; i++ {
		ipad[i] = k[i] ^ 0x36
		opad[i] = k[i] ^ 0x5c
	}
	inner := blake2sHash(ipad[:], data)
	return blake2sHash(opad[:], inner[:])
}

func kdf1(key, input []byte) [32]byte {
	prk := hmacBlake2s(key, input)
	return hmacBlake2s(prk[:], []byte{1})
}

func kdf2(key, input []byte) ([32]byte, [32]byte) {
	prk := hmacBlake2s(key, input)
	t1 := hmacBlake2s(prk[:], []byte{1})
	var in2 [33]byte
	copy(in2[:32], t1[:])
	in2[32] = 2
	t2 := hmacBlake2s(prk[:], in2[:])
	return t1, t2
}

func buildWireGuardHandshakeInit(privKeyB64, peerPubB64 string) ([]byte, error) {
	privRaw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(privKeyB64))
	if err != nil || len(privRaw) != 32 {
		return nil, errors.New("invalid private key")
	}
	peerRaw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(peerPubB64))
	if err != nil || len(peerRaw) != 32 {
		return nil, errors.New("invalid peer public key")
	}

	staticPriv, err := ecdh.X25519().NewPrivateKey(privRaw)
	if err != nil {
		return nil, err
	}
	staticPub := staticPriv.PublicKey().Bytes()

	peerPub, err := ecdh.X25519().NewPublicKey(peerRaw)
	if err != nil {
		return nil, err
	}

	ephemPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	ephemPub := ephemPriv.PublicKey().Bytes()

	ck := blake2sHash([]byte(wgConstruction))
	h := blake2sHash(ck[:], []byte(wgIdentifier))
	h = blake2sHash(h[:], peerRaw)

	ck = kdf1(ck[:], ephemPub)
	h = blake2sHash(h[:], ephemPub)

	ss1, err := ephemPriv.ECDH(peerPub)
	if err != nil {
		return nil, err
	}
	var key [32]byte
	ck, key = kdf2(ck[:], ss1)

	aead1, err := chacha20poly1305.New(key[:])
	if err != nil {
		return nil, err
	}
	var zeroNonce [12]byte
	encStatic := aead1.Seal(nil, zeroNonce[:], staticPub, h[:])
	h = blake2sHash(h[:], encStatic)

	ss2, err := staticPriv.ECDH(peerPub)
	if err != nil {
		return nil, err
	}
	ck, key = kdf2(ck[:], ss2)

	aead2, err := chacha20poly1305.New(key[:])
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var tai [12]byte
	binary.BigEndian.PutUint64(tai[:8], uint64(now.Unix())+4611686018427387914)
	binary.BigEndian.PutUint32(tai[8:], uint32(now.Nanosecond()))
	encTimestamp := aead2.Seal(nil, zeroNonce[:], tai[:], h[:])

	pkt := make([]byte, 148)
	pkt[0] = 1
	var senderIdx [4]byte
	_, _ = rand.Read(senderIdx[:])
	copy(pkt[4:8], senderIdx[:])
	copy(pkt[8:40], ephemPub)
	copy(pkt[40:88], encStatic)
	copy(pkt[88:116], encTimestamp)

	mac1Key := blake2sHash([]byte(wgLabelMAC1), peerRaw)
	macH, err := blake2s.New128(mac1Key[:])
	if err != nil {
		return nil, err
	}
	macH.Write(pkt[:116])
	copy(pkt[116:132], macH.Sum(nil))
	return pkt, nil
}

func randInt(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

func probeWarpEndpoint(ctx context.Context, endpoint, privKeyB64 string) (time.Duration, bool) {
	initPkt, err := buildWireGuardHandshakeInit(privKeyB64, warpServerPubKey)
	if err != nil {
		return 0, false
	}

	d := net.Dialer{Timeout: 1200 * time.Millisecond}
	conn, err := d.DialContext(ctx, "udp4", endpoint)
	if err != nil {
		return 0, false
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(1200 * time.Millisecond))

	for i := 0; i < 5; i++ {
		sz := 50 + randInt(51)
		junk := make([]byte, sz)
		_, _ = rand.Read(junk)
		_, _ = conn.Write(junk)
	}

	start := time.Now()
	if _, err := conn.Write(initPkt); err != nil {
		return 0, false
	}

	buf := make([]byte, 256)
	n, err := conn.Read(buf)
	if err != nil || n < 92 {
		return 0, false
	}
	if buf[0] != 2 {
		return 0, false
	}
	return time.Since(start), true
}

func checkWarpEndpoint(ctx context.Context, endpoint, privKeyB64 string) (time.Duration, bool) {
	if strings.TrimSpace(endpoint) == "" || strings.TrimSpace(privKeyB64) == "" {
		return 0, false
	}
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return 0, false
		}
		if rtt, ok := probeWarpEndpoint(ctx, endpoint, privKeyB64); ok {
			return rtt, true
		}
	}
	return 0, false
}

func generateWarpCandidates(count int) []string {
	prefixes := []string{
		"188.114.96.",
		"188.114.97.",
		"188.114.98.",
		"188.114.99.",
		"162.159.192.",
		"162.159.193.",
	}
	seen := make(map[string]bool, count)
	out := make([]string, 0, count)

	for len(out) < count {
		var prefix string
		if len(out) < (count*4)/5 {
			prefix = prefixes[randInt(4)]
		} else {
			prefix = prefixes[randInt(len(prefixes))]
		}
		host := 1 + randInt(254)
		port := warpScanPorts[randInt(len(warpScanPorts))]
		ep := fmt.Sprintf("%s%d:%d", prefix, host, port)
		if !seen[ep] {
			seen[ep] = true
			out = append(out, ep)
		}
	}
	return out
}

func scanWarpEndpoints(ctx context.Context, privKeyB64 string, maxResults int) ([]warpEndpointResult, error) {
	if maxResults <= 0 {
		maxResults = 25
	}
	candidates := generateWarpCandidates(200)
	scanCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan string, len(candidates))
	for _, c := range candidates {
		jobs <- c
	}
	close(jobs)

	var mu sync.Mutex
	results := make([]warpEndpointResult, 0, maxResults)

	workers := 32
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ep := range jobs {
				if scanCtx.Err() != nil {
					return
				}
				rtt, ok := probeWarpEndpoint(scanCtx, ep, privKeyB64)
				if !ok {
					continue
				}
				mu.Lock()
				results = append(results, warpEndpointResult{Endpoint: ep, RTT: rtt})
				done := len(results) >= maxResults
				mu.Unlock()
				if done {
					cancel()
					return
				}
			}
		}()
	}
	wg.Wait()

	if len(results) == 0 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("no responsive routes found on this network")
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].RTT < results[j].RTT
	})

	// Re-probe the top 3 candidates once to eliminate initial UDP NAT warmup jitter.
	topN := 3
	if len(results) < topN {
		topN = len(results)
	}
	for i := 0; i < topN; i++ {
		if ctx.Err() != nil {
			break
		}
		if rtt2, ok := probeWarpEndpoint(ctx, results[i].Endpoint, privKeyB64); ok && rtt2 < results[i].RTT {
			results[i].RTT = rtt2
		}
	}
	sort.Slice(results[:topN], func(i, j int) bool {
		return results[i].RTT < results[j].RTT
	})
	return results, nil
}

func base64KeyToHex(b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(raw) != 32 {
		return "", errors.New("invalid 32-byte key")
	}
	return hex.EncodeToString(raw), nil
}

func buildStrictUAPI(privKeyB64, endpoint string) (string, error) {
	privHex, err := base64KeyToHex(privKeyB64)
	if err != nil {
		return "", err
	}
	pubHex, err := base64KeyToHex(warpServerPubKey)
	if err != nil {
		return "", err
	}
	ep := strings.TrimSpace(endpoint)
	ap, err := netip.ParseAddrPort(ep)
	if err != nil || !ap.Addr().Is4() || ap.Port() == 0 {
		return "", errors.New("invalid endpoint")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\n", privHex)
	b.WriteString("jc=5\n")
	b.WriteString("jmin=50\n")
	b.WriteString("jmax=100\n")
	b.WriteString("s1=0\n")
	b.WriteString("s2=0\n")
	b.WriteString("h1=1\n")
	b.WriteString("h2=2\n")
	b.WriteString("h3=3\n")
	b.WriteString("h4=4\n")
	b.WriteString("replace_peers=true\n")
	fmt.Fprintf(&b, "public_key=%s\n", pubHex)
	fmt.Fprintf(&b, "endpoint=%s\n", ap.String())
	b.WriteString("allowed_ip=0.0.0.0/0\n")
	b.WriteString("allowed_ip=::/0\n")
	b.WriteString("persistent_keepalive_interval=25\n")
	return b.String(), nil
}
