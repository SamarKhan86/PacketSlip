package com.packetslip.app

import android.content.Context
import org.json.JSONObject
import java.io.File

data class OnlineIdentity(
    val privateKey: String,
    val publicKey: String,
    val addressV4: String,
    val addressV6: String = "",
)

object TunnelStore {
    private const val IDENTITY_FILE = "online_identity.json"
    private const val ENDPOINT_FILE = "cached_endpoint.txt"

    fun hasIdentity(context: Context): Boolean = loadIdentity(context) != null

    fun loadIdentity(context: Context): OnlineIdentity? {
        val file = File(context.filesDir, IDENTITY_FILE)
        if (!file.exists()) return null
        return runCatching {
            val obj = JSONObject(file.readText())
            val priv = obj.optString("private_key").trim()
            val pub = obj.optString("public_key").trim()
            val addr = obj.optString("address_v4").trim().ifEmpty { "172.16.0.2/32" }
            val addr6 = obj.optString("address_v6").trim()
            if (priv.isEmpty()) null else OnlineIdentity(priv, pub, addr, addr6)
        }.getOrNull()
    }

    fun saveIdentity(context: Context, identity: OnlineIdentity) {
        val obj = JSONObject().apply {
            put("private_key", identity.privateKey)
            put("public_key", identity.publicKey)
            put("address_v4", identity.addressV4)
            if (identity.addressV6.isNotBlank()) {
                put("address_v6", identity.addressV6)
            }
        }
        writeAtomic(File(context.filesDir, IDENTITY_FILE), obj.toString())
    }

    fun loadEndpoint(context: Context): String? {
        val file = File(context.filesDir, ENDPOINT_FILE)
        if (!file.exists()) return null
        return runCatching { file.readText().trim().ifEmpty { null } }.getOrNull()
    }

    fun saveEndpoint(context: Context, endpoint: String) {
        writeAtomic(File(context.filesDir, ENDPOINT_FILE), endpoint.trim())
    }

    fun clearEndpoint(context: Context) {
        File(context.filesDir, ENDPOINT_FILE).delete()
    }

    private fun writeAtomic(target: File, content: String) {
        val tmp = File(target.parentFile, "${target.name}.tmp")
        tmp.writeText(content)
        if (!tmp.renameTo(target)) {
            target.writeText(content)
            tmp.delete()
        }
    }
}
