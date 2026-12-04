package com.packetslip.app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.VpnService
import android.os.Build
import androidx.core.app.NotificationCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import org.json.JSONObject

class PacketSlipVpnService : VpnService() {

    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var connectJob: Job? = null
    private var statsJob: Job? = null

    @Volatile
    private var tunnelHandle: Int = -1

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_DISCONNECT -> {
                teardownAndStop(
                    phase = ConnectionPhase.DISCONNECTED,
                    detail = "Disconnected",
                    errorMessage = null,
                )
                return START_NOT_STICKY
            }
            ACTION_SWITCH_ROUTE -> {
                if (!TunnelStore.isLicensed(this)) {
                    stopSelf()
                    return START_NOT_STICKY
                }
                TunnelStore.clearEndpoint(this)
                startConnectionFlow(forceRescan = true)
                return START_STICKY
            }
            ACTION_CONNECT, null -> {
                if (!TunnelStore.isLicensed(this)) {
                    stopSelf()
                    return START_NOT_STICKY
                }
                startConnectionFlow(forceRescan = false)
                return START_STICKY
            }
        }
        return START_NOT_STICKY
    }

    private fun startConnectionFlow(forceRescan: Boolean = false) {
        connectJob?.cancel()
        statsJob?.cancel()
        ensureNotificationChannel()
        promoteForeground("Connecting...", "Preparing secure connection")

        connectJob = serviceScope.launch {
            try {
                // 1. Load or register one-time online identity.
                var identity = TunnelStore.loadIdentity(this@PacketSlipVpnService)
                if (identity == null) {
                    TunnelState.update {
                        it.copy(
                            phase = ConnectionPhase.SETTING_UP,
                            statusDetail = "Completing one-time online setup...",
                            errorMessage = null,
                            needsHotspotDialog = false,
                        )
                    }
                    updateNotification("One-time setup", "Initializing online profile...")
                    val regJson = JSONObject(NativeTunnel.registerIdentity())
                    if (!regJson.optBoolean("ok", false)) {
                        val blocked = regJson.optBoolean("blocked", false)
                        if (blocked) {
                            teardownAndStop(
                                phase = ConnectionPhase.DISCONNECTED,
                                detail = "Switch to mobile data once to finish setup",
                                errorMessage = null,
                                showHotspotDialog = true,
                            )
                        } else {
                            teardownAndStop(
                                phase = ConnectionPhase.ERROR,
                                detail = "One-time setup failed",
                                errorMessage = "Could not finish one-time setup. Check your internet connection and try again.",
                            )
                        }
                        return@launch
                    }
                    identity = OnlineIdentity(
                        privateKey = regJson.getString("private_key"),
                        publicKey = regJson.optString("public_key"),
                        addressV4 = regJson.optString("address_v4", "172.16.0.2/32"),
                        addressV6 = regJson.optString("address_v6", ""),
                    )
                    TunnelStore.saveIdentity(this@PacketSlipVpnService, identity)
                    TunnelState.update { it.copy(isSetupComplete = true) }
                }

                // 2. Try cached route first, then scan if needed (with 1 automatic rescan fallback).
                val cached = if (forceRescan) null else TunnelStore.loadEndpoint(this@PacketSlipVpnService)
                var chosenEndpoint: String? = null
                var chosenRtt: Long? = null

                if (!cached.isNullOrBlank()) {
                    TunnelState.update {
                        it.copy(
                            phase = ConnectionPhase.CONNECTING,
                            statusDetail = "Checking saved route...",
                            errorMessage = null,
                        )
                    }
                    val rtt = NativeTunnel.checkEndpoint(cached, identity.privateKey)
                    if (rtt >= 0L) {
                        chosenEndpoint = cached
                        chosenRtt = rtt
                    }
                }

                if (chosenEndpoint == null) {
                    val scanned = scanRoute(identity.privateKey) ?: return@launch
                    chosenEndpoint = scanned.first
                    chosenRtt = scanned.second
                }

                // 3. Establish TUN interface and verify live handshake.
                var established = bringUpAndVerify(identity, chosenEndpoint, chosenRtt)
                if (!established && cached == chosenEndpoint) {
                    // Cached endpoint failed handshake; clear and rescan once automatically.
                    TunnelStore.clearEndpoint(this@PacketSlipVpnService)
                    val rescanned = scanRoute(identity.privateKey) ?: return@launch
                    chosenEndpoint = rescanned.first
                    chosenRtt = rescanned.second
                    established = bringUpAndVerify(identity, chosenEndpoint, chosenRtt)
                }

                if (!established) {
                    teardownAndStop(
                        phase = ConnectionPhase.ERROR,
                        detail = "Connection timed out",
                        errorMessage = "Could not establish a live connection on this network. Tap Connect to try another route.",
                    )
                    return@launch
                }

                val connectedAt = System.currentTimeMillis()
                TunnelState.update {
                    it.copy(
                        phase = ConnectionPhase.CONNECTED,
                        statusDetail = "All apps & games protected",
                        latencyMs = chosenRtt,
                        rxBytes = 0L,
                        txBytes = 0L,
                        connectedSinceMs = connectedAt,
                        isSetupComplete = true,
                        errorMessage = null,
                    )
                }
                val rttLabel = chosenRtt?.let { " • ${it} ms" } ?: ""
                updateNotification("PacketSlip Connected", "All apps & games active$rttLabel")
                startStatsLoop()
            } catch (_: kotlinx.coroutines.CancellationException) {
                // Handled by teardown.
            } catch (t: Throwable) {
                teardownAndStop(
                    phase = ConnectionPhase.ERROR,
                    detail = "Connection failed",
                    errorMessage = t.message ?: "Unexpected connection error.",
                )
            }
        }
    }

    private suspend fun scanRoute(privKey: String): Pair<String, Long>? {
        TunnelState.update {
            it.copy(
                phase = ConnectionPhase.SCANNING,
                statusDetail = "Finding fastest route on this network...",
                errorMessage = null,
            )
        }
        updateNotification("PacketSlip", "Finding fastest route...")
        val scanJson = JSONObject(NativeTunnel.scanBestEndpoint(privKey))
        if (!scanJson.optBoolean("ok", false)) {
            teardownAndStop(
                phase = ConnectionPhase.ERROR,
                detail = "No route available",
                errorMessage = "No responsive route was found on this network. Try reconnecting or switching networks.",
            )
            return null
        }
        val endpoint = scanJson.getString("endpoint")
        val rttMs = scanJson.optLong("rtt_ms", 0L)
        TunnelStore.saveEndpoint(this@PacketSlipVpnService, endpoint)
        return endpoint to rttMs
    }

    private suspend fun bringUpAndVerify(
        identity: OnlineIdentity,
        endpoint: String,
        rttMs: Long?,
    ): Boolean {
        closeActiveTunnel()
        TunnelState.update {
            it.copy(
                phase = ConnectionPhase.CONNECTING,
                statusDetail = "Starting secure connection...",
                latencyMs = rttMs,
            )
        }
        updateNotification("PacketSlip", "Starting secure connection...")

        val ipv4 = identity.addressV4.substringBefore("/").trim().ifEmpty { "172.16.0.2" }
        val ipv6 = identity.addressV6.substringBefore("/").trim()
        val builder = Builder()
            .setSession("PacketSlip")
            .addAddress(ipv4, 32)
            .addRoute("0.0.0.0", 0)
            .addDnsServer("1.1.1.1")
            .addDnsServer("1.0.0.1")
            .setMtu(1360)
            .setBlocking(false)

        if (ipv6.isNotEmpty() && ipv6.contains(":")) {
            runCatching {
                builder.addAddress(ipv6, 128)
                builder.addRoute("::", 0)
                builder.addDnsServer("2606:4700:4700::1111")
            }
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            builder.setMetered(false)
        }

        runCatching { builder.addDisallowedApplication(packageName) }

        val pfd = builder.establish() ?: return false
        val fd = pfd.detachFd()
        val handle = NativeTunnel.awgTurnOn(fd, identity.privateKey, endpoint)
        if (handle < 0) {
            return false
        }
        tunnelHandle = handle

        // Verify live handshake within 6 seconds.
        repeat(24) {
            if (tunnelHandle != handle) return false
            if (NativeTunnel.awgGetHandshakeTime(handle) > 0L) {
                return true
            }
            delay(250L)
        }

        closeActiveTunnel()
        return false
    }

    private fun startStatsLoop() {
        statsJob?.cancel()
        statsJob = serviceScope.launch {
            while (isActive && tunnelHandle >= 0) {
                val raw = NativeTunnel.awgGetTransferBytes(tunnelHandle)
                val parts = raw.split(",")
                if (parts.size == 2) {
                    val rx = parts[0].toLongOrNull() ?: 0L
                    val tx = parts[1].toLongOrNull() ?: 0L
                    TunnelState.update { it.copy(rxBytes = rx, txBytes = tx) }
                }
                delay(1500L)
            }
        }
    }

    private fun closeActiveTunnel() {
        val h = tunnelHandle
        tunnelHandle = -1
        if (h >= 0) {
            NativeTunnel.awgTurnOff(h)
        }
    }

    private fun teardownAndStop(
        phase: ConnectionPhase,
        detail: String,
        errorMessage: String?,
        showHotspotDialog: Boolean = false,
    ) {
        connectJob?.cancel()
        statsJob?.cancel()
        closeActiveTunnel()
        TunnelState.update {
            it.copy(
                phase = phase,
                statusDetail = detail,
                connectedSinceMs = null,
                rxBytes = 0L,
                txBytes = 0L,
                errorMessage = errorMessage,
                needsHotspotDialog = showHotspotDialog,
                isSetupComplete = TunnelStore.hasIdentity(this),
            )
        }
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    override fun onRevoke() {
        teardownAndStop(
            phase = ConnectionPhase.DISCONNECTED,
            detail = "Disconnected by system",
            errorMessage = null,
        )
        super.onRevoke()
    }

    override fun onDestroy() {
        closeActiveTunnel()
        serviceScope.cancel()
        super.onDestroy()
    }

    private fun ensureNotificationChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val manager = getSystemService(NotificationManager::class.java)
            val channel = NotificationChannel(
                CHANNEL_ID,
                "PacketSlip Connection",
                NotificationManager.IMPORTANCE_LOW,
            ).apply {
                description = "Shows active PacketSlip connection status"
                setShowBadge(false)
            }
            manager.createNotificationChannel(channel)
        }
    }

    private fun buildNotification(title: String, text: String): Notification {
        val openIntent = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            },
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )

        val disconnectIntent = PendingIntent.getService(
            this,
            1,
            Intent(this, PacketSlipVpnService::class.java).apply {
                action = ACTION_DISCONNECT
            },
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )

        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.drawable.packetslip_logo)
            .setContentTitle(title)
            .setContentText(text)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(openIntent)
            .addAction(0, "Disconnect", disconnectIntent)
            .build()
    }

    private fun promoteForeground(title: String, text: String) {
        val notification = buildNotification(title, text)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(
                NOTIFICATION_ID,
                notification,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE,
            )
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
    }

    private fun updateNotification(title: String, text: String) {
        val manager = getSystemService(NotificationManager::class.java)
        manager.notify(NOTIFICATION_ID, buildNotification(title, text))
    }

    companion object {
        const val ACTION_CONNECT = "com.packetslip.app.ACTION_CONNECT"
        const val ACTION_DISCONNECT = "com.packetslip.app.ACTION_DISCONNECT"
        const val ACTION_SWITCH_ROUTE = "com.packetslip.app.ACTION_SWITCH_ROUTE"
        private const val CHANNEL_ID = "packetslip_vpn"
        private const val NOTIFICATION_ID = 1001

        fun start(context: Context) {
            val intent = Intent(context, PacketSlipVpnService::class.java).apply {
                action = ACTION_CONNECT
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                context.startForegroundService(intent)
            } else {
                context.startService(intent)
            }
        }

        fun switchRoute(context: Context) {
            val intent = Intent(context, PacketSlipVpnService::class.java).apply {
                action = ACTION_SWITCH_ROUTE
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                context.startForegroundService(intent)
            } else {
                context.startService(intent)
            }
        }

        fun stop(context: Context) {
            val intent = Intent(context, PacketSlipVpnService::class.java).apply {
                action = ACTION_DISCONNECT
            }
            context.startService(intent)
        }
    }
}
