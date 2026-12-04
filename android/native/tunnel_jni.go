package main

/*
#include <jni.h>
#include <stdlib.h>

static const char* jni_get_utf(JNIEnv* env, jstring s) {
    if (s == NULL) return NULL;
    return (*env)->GetStringUTFChars(env, s, NULL);
}

static void jni_release_utf(JNIEnv* env, jstring s, const char* c) {
    if (s != NULL && c != NULL) {
        (*env)->ReleaseStringUTFChars(env, s, c);
    }
}

static jstring jni_new_utf(JNIEnv* env, const char* c) {
    if (c == NULL) return NULL;
    return (*env)->NewStringUTF(env, c);
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/amnezia-vpn/amneziawg-go/conn"
	"github.com/amnezia-vpn/amneziawg-go/device"
	"github.com/amnezia-vpn/amneziawg-go/tun"
)

var (
	tunnelsMu  sync.Mutex
	tunnels    = make(map[int32]*device.Device)
	nextHandle int32 = 1
)

func goStringFromJ(env *C.JNIEnv, js C.jstring) string {
	cs := C.jni_get_utf(env, js)
	if cs == nil {
		return ""
	}
	defer C.jni_release_utf(env, js, cs)
	return C.GoString(cs)
}

func jStringFromGo(env *C.JNIEnv, s string) C.jstring {
	cs := C.CString(s)
	defer C.free(unsafe.Pointer(cs))
	return C.jni_new_utf(env, cs)
}

//export Java_com_packetslip_app_NativeTunnel_awgTurnOn
func Java_com_packetslip_app_NativeTunnel_awgTurnOn(env *C.JNIEnv, cls C.jclass, tunFd C.jint, privKeyJ C.jstring, endpointJ C.jstring) C.jint {
	if tunFd < 0 {
		return -1
	}
	privKey := goStringFromJ(env, privKeyJ)
	endpoint := goStringFromJ(env, endpointJ)

	uapi, err := buildStrictUAPI(privKey, endpoint)
	if err != nil {
		return -2
	}

	tunDev, _, err := tun.CreateUnmonitoredTUNFromFD(int(tunFd))
	if err != nil {
		return -3
	}

	logger := device.NewLogger(device.LogLevelSilent, "")
	dev := device.NewDevice(tunDev, conn.NewDefaultBind(), logger)
	if err := dev.IpcSet(uapi); err != nil {
		dev.Close()
		return -4
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return -5
	}

	tunnelsMu.Lock()
	h := nextHandle
	nextHandle++
	if nextHandle <= 0 {
		nextHandle = 1
	}
	tunnels[h] = dev
	tunnelsMu.Unlock()
	return C.jint(h)
}

//export Java_com_packetslip_app_NativeTunnel_awgTurnOff
func Java_com_packetslip_app_NativeTunnel_awgTurnOff(env *C.JNIEnv, cls C.jclass, handle C.jint) {
	tunnelsMu.Lock()
	dev, ok := tunnels[int32(handle)]
	if ok {
		delete(tunnels, int32(handle))
	}
	tunnelsMu.Unlock()
	if ok && dev != nil {
		dev.Close()
	}
}

//export Java_com_packetslip_app_NativeTunnel_awgGetHandshakeTime
func Java_com_packetslip_app_NativeTunnel_awgGetHandshakeTime(env *C.JNIEnv, cls C.jclass, handle C.jint) C.jlong {
	tunnelsMu.Lock()
	dev := tunnels[int32(handle)]
	tunnelsMu.Unlock()
	if dev == nil {
		return 0
	}
	state, err := dev.IpcGet()
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(state, "\n") {
		if strings.HasPrefix(line, "last_handshake_time_sec=") {
			v := strings.TrimSpace(strings.TrimPrefix(line, "last_handshake_time_sec="))
			if sec, err := strconv.ParseInt(v, 10, 64); err == nil {
				return C.jlong(sec)
			}
		}
	}
	return 0
}

//export Java_com_packetslip_app_NativeTunnel_awgGetTransferBytes
func Java_com_packetslip_app_NativeTunnel_awgGetTransferBytes(env *C.JNIEnv, cls C.jclass, handle C.jint) C.jstring {
	tunnelsMu.Lock()
	dev := tunnels[int32(handle)]
	tunnelsMu.Unlock()
	if dev == nil {
		return jStringFromGo(env, "0,0")
	}
	state, err := dev.IpcGet()
	if err != nil {
		return jStringFromGo(env, "0,0")
	}
	var rx, tx int64
	for _, line := range strings.Split(state, "\n") {
		if strings.HasPrefix(line, "rx_bytes=") {
			rx, _ = strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "rx_bytes=")), 10, 64)
		} else if strings.HasPrefix(line, "tx_bytes=") {
			tx, _ = strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "tx_bytes=")), 10, 64)
		}
	}
	return jStringFromGo(env, fmt.Sprintf("%d,%d", rx, tx))
}

//export Java_com_packetslip_app_NativeTunnel_registerIdentity
func Java_com_packetslip_app_NativeTunnel_registerIdentity(env *C.JNIEnv, cls C.jclass) C.jstring {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	id, blocked, err := registerWarpIdentity(ctx)
	if err != nil {
		out, _ := json.Marshal(map[string]any{
			"ok":      false,
			"blocked": blocked,
			"error":   err.Error(),
		})
		return jStringFromGo(env, string(out))
	}
	out, _ := json.Marshal(map[string]any{
		"ok":          true,
		"private_key": id.PrivateKey,
		"public_key":  id.PublicKey,
		"address_v4":  id.AddressV4,
		"address_v6":  id.AddressV6,
	})
	return jStringFromGo(env, string(out))
}

//export Java_com_packetslip_app_NativeTunnel_scanBestEndpoint
func Java_com_packetslip_app_NativeTunnel_scanBestEndpoint(env *C.JNIEnv, cls C.jclass, privKeyJ C.jstring) C.jstring {
	privKey := goStringFromJ(env, privKeyJ)
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()

	results, err := scanWarpEndpoints(ctx, privKey, 25)
	if err != nil || len(results) == 0 {
		msg := "no responsive routes found"
		if err != nil {
			msg = err.Error()
		}
		out, _ := json.Marshal(map[string]any{
			"ok":    false,
			"error": msg,
		})
		return jStringFromGo(env, string(out))
	}
	best := results[0]
	out, _ := json.Marshal(map[string]any{
		"ok":       true,
		"endpoint": best.Endpoint,
		"rtt_ms":   best.RTT.Milliseconds(),
	})
	return jStringFromGo(env, string(out))
}

//export Java_com_packetslip_app_NativeTunnel_checkEndpoint
func Java_com_packetslip_app_NativeTunnel_checkEndpoint(env *C.JNIEnv, cls C.jclass, endpointJ C.jstring, privKeyJ C.jstring) C.jlong {
	endpoint := goStringFromJ(env, endpointJ)
	privKey := goStringFromJ(env, privKeyJ)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	rtt, ok := checkWarpEndpoint(ctx, endpoint, privKey)
	if !ok {
		return -1
	}
	return C.jlong(rtt.Milliseconds())
}

//export Java_com_packetslip_app_NativeTunnel_verifyLicenseToken
func Java_com_packetslip_app_NativeTunnel_verifyLicenseToken(env *C.JNIEnv, cls C.jclass, tokenJ C.jstring, deviceJ C.jstring) C.jboolean {
	token := goStringFromJ(env, tokenJ)
	device := goStringFromJ(env, deviceJ)
	if _, err := verifyAndroidLicenseToken(token, device); err != nil {
		return 0
	}
	return 1
}

//export Java_com_packetslip_app_NativeTunnel_activateLicense
func Java_com_packetslip_app_NativeTunnel_activateLicense(env *C.JNIEnv, cls C.jclass, rawKeyJ C.jstring, deviceJ C.jstring) C.jstring {
	rawKey := goStringFromJ(env, rawKeyJ)
	device := goStringFromJ(env, deviceJ)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	token, payload, err := activateAndroidLicense(ctx, rawKey, device)
	if err != nil {
		out, _ := json.Marshal(map[string]any{
			"ok":    false,
			"error": err.Error(),
		})
		return jStringFromGo(env, string(out))
	}
	out, _ := json.Marshal(map[string]any{
		"ok":    true,
		"token": token,
		"key":   payload.Key,
	})
	return jStringFromGo(env, string(out))
}

func main() {}
