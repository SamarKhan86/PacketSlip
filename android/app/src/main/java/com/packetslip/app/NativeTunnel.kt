package com.packetslip.app

object NativeTunnel {
    init {
        System.loadLibrary("packetslip")
    }

    external fun awgTurnOn(tunFd: Int, privKey: String, endpoint: String): Int
    external fun awgTurnOff(handle: Int)
    external fun awgGetHandshakeTime(handle: Int): Long
    external fun awgGetTransferBytes(handle: Int): String
    external fun registerIdentity(): String
    external fun scanBestEndpoint(privKey: String): String
    external fun checkEndpoint(endpoint: String, privKey: String): Long
    external fun verifyLicenseToken(token: String, device: String): Boolean
    external fun activateLicense(rawKey: String, device: String): String
}
