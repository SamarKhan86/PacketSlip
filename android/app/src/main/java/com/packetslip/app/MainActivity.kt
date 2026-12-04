package com.packetslip.app

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject

private val BgCanvas = Color(0xFF0B101B)
private val CardSurface = Color(0xFF121A2B)
private val CardBorder = Color(0xFF1E293B)
private val PrimaryBlue = Color(0xFF2563EB)
private val PrimaryBlueGlow = Color(0xFF3B82F6)
private val EmeraldActive = Color(0xFF22C55E)
private val AmberWarn = Color(0xFFF59E0B)
private val RedDanger = Color(0xFFEF4444)
private val TextPrimary = Color(0xFFF8FAFC)
private val TextSecondary = Color(0xFF94A3B8)
private val TextMuted = Color(0xFF64748B)

private val PacketSlipColors = darkColorScheme(
    primary = PrimaryBlue,
    onPrimary = Color.White,
    background = BgCanvas,
    onBackground = TextPrimary,
    surface = CardSurface,
    onSurface = TextPrimary,
    surfaceVariant = Color(0xFF182235),
    onSurfaceVariant = TextSecondary,
    outline = CardBorder,
)

class MainActivity : ComponentActivity() {

    private val vpnPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        if (result.resultCode == Activity.RESULT_OK) {
            PacketSlipVpnService.start(this)
        } else {
            TunnelState.update {
                it.copy(
                    phase = ConnectionPhase.DISCONNECTED,
                    statusDetail = "VPN permission is required to connect",
                )
            }
        }
    }

    private val notificationPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { _ ->
        proceedToVpnPermission()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(android.graphics.Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(android.graphics.Color.TRANSPARENT),
        )

        val hasIdentity = TunnelStore.hasIdentity(this)
        TunnelState.update { it.copy(isSetupComplete = hasIdentity) }

        setContent {
            MaterialTheme(colorScheme = PacketSlipColors) {
                var isLicensed by remember { mutableStateOf(TunnelStore.isLicensed(this@MainActivity)) }
                if (!isLicensed) {
                    ActivationScreen(
                        onActivated = { token ->
                            TunnelStore.saveLicenseToken(this@MainActivity, token)
                            isLicensed = true
                        },
                        onGetKeyClick = {
                            runCatching {
                                startActivity(
                                    Intent(
                                        Intent.ACTION_VIEW,
                                        Uri.parse("https://packetslip.pages.dev/#pricing"),
                                    ),
                                )
                            }
                        },
                        deviceFingerprint = { TunnelStore.deviceFingerprint(this@MainActivity) },
                    )
                } else {
                    PacketSlipScreen(
                        onConnectClick = { requestConnect() },
                        onDisconnectClick = { PacketSlipVpnService.stop(this) },
                        onSwitchRouteClick = { PacketSlipVpnService.switchRoute(this) },
                    )
                }
            }
        }
    }

    private fun requestConnect() {
        TunnelState.clearError()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            val granted = ContextCompat.checkSelfPermission(
                this,
                Manifest.permission.POST_NOTIFICATIONS,
            ) == PackageManager.PERMISSION_GRANTED
            if (!granted) {
                notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
                return
            }
        }
        proceedToVpnPermission()
    }

    private fun proceedToVpnPermission() {
        val prepIntent = VpnService.prepare(this)
        if (prepIntent != null) {
            vpnPermissionLauncher.launch(prepIntent)
        } else {
            PacketSlipVpnService.start(this)
        }
    }
}

@Composable
private fun ActivationScreen(
    onActivated: (String) -> Unit,
    onGetKeyClick: () -> Unit,
    deviceFingerprint: () -> String,
) {
    var keyInput by remember { mutableStateOf("") }
    var errorText by remember { mutableStateOf<String?>(null) }
    var activating by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    Surface(
        modifier = Modifier.fillMaxSize(),
        color = BgCanvas,
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .statusBarsPadding()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 20.dp),
            verticalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Image(
                    painter = painterResource(id = R.drawable.packetslip_logo),
                    contentDescription = "PacketSlip",
                    modifier = Modifier
                        .size(34.dp)
                        .clip(RoundedCornerShape(8.dp)),
                )
                Column {
                    Text(
                        text = "PacketSlip",
                        color = TextPrimary,
                        fontSize = 19.sp,
                        fontWeight = FontWeight.Bold,
                        letterSpacing = (-0.3).sp,
                    )
                    Text(
                        text = "Activation Required",
                        color = TextSecondary,
                        fontSize = 12.sp,
                    )
                }
            }

            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(24.dp),
                color = CardSurface,
                border = BorderStroke(1.dp, CardBorder),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(22.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    Text(
                        text = "Activate PacketSlip",
                        color = TextPrimary,
                        fontSize = 22.sp,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        text = "Enter your license key to unlock this Android device. Each key covers 1 Windows PC and 1 Android phone.",
                        color = TextSecondary,
                        fontSize = 14.sp,
                        lineHeight = 20.sp,
                    )

                    OutlinedTextField(
                        value = keyInput,
                        onValueChange = {
                            keyInput = it.uppercase()
                            if (errorText != null) errorText = null
                        },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        enabled = !activating,
                        label = { Text("License key") },
                        placeholder = {
                            Text(
                                text = "PSLP-XXXX-XXXX-XXXX-XXXX",
                                fontFamily = FontFamily.Monospace,
                                color = TextMuted,
                            )
                        },
                        textStyle = MaterialTheme.typography.bodyLarge.copy(
                            fontFamily = FontFamily.Monospace,
                            color = TextPrimary,
                        ),
                        shape = RoundedCornerShape(14.dp),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = PrimaryBlueGlow,
                            unfocusedBorderColor = CardBorder,
                            focusedContainerColor = BgCanvas,
                            unfocusedContainerColor = BgCanvas,
                            focusedLabelColor = PrimaryBlueGlow,
                            unfocusedLabelColor = TextSecondary,
                            cursorColor = PrimaryBlueGlow,
                        ),
                    )

                    if (errorText != null) {
                        Text(
                            text = errorText!!,
                            color = RedDanger,
                            fontSize = 13.sp,
                            lineHeight = 18.sp,
                        )
                    } else {
                        Text(
                            text = "Verified once online; subsequent launches work offline.",
                            color = TextMuted,
                            fontSize = 12.sp,
                        )
                    }

                    Button(
                        onClick = {
                            if (activating) return@Button
                            val raw = keyInput.trim()
                            if (raw.isEmpty()) {
                                errorText = "Enter your license key to continue."
                                return@Button
                            }
                            activating = true
                            errorText = null
                            scope.launch {
                                val resultJson = withContext(Dispatchers.IO) {
                                    runCatching {
                                        NativeTunnel.activateLicense(raw, deviceFingerprint())
                                    }.getOrElse {
                                        """{"ok":false,"error":"Activation failed unexpectedly."}"""
                                    }
                                }
                                val parsed = runCatching { JSONObject(resultJson) }.getOrNull()
                                activating = false
                                if (parsed != null && parsed.optBoolean("ok", false)) {
                                    val token = parsed.optString("token", "")
                                    if (token.isNotEmpty()) {
                                        onActivated(token)
                                    } else {
                                        errorText = "Invalid activation response."
                                    }
                                } else {
                                    errorText = parsed?.optString("error")
                                        ?.takeIf { it.isNotBlank() }
                                        ?: "Activation failed. Check your key and connection."
                                }
                            }
                        },
                        enabled = !activating,
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(52.dp),
                        shape = RoundedCornerShape(14.dp),
                        colors = ButtonDefaults.buttonColors(
                            containerColor = PrimaryBlue,
                            contentColor = Color.White,
                        ),
                    ) {
                        if (activating) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(20.dp),
                                strokeWidth = 2.dp,
                                color = Color.White,
                            )
                            Spacer(modifier = Modifier.width(10.dp))
                            Text("Activating...", fontWeight = FontWeight.SemiBold)
                        } else {
                            Text("Activate PacketSlip", fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                        }
                    }

                    TextButton(
                        onClick = onGetKeyClick,
                        modifier = Modifier.align(Alignment.CenterHorizontally),
                    ) {
                        Text("Need a license key? Get PacketSlip", color = PrimaryBlueGlow)
                    }
                }
            }
        }
    }
}

@Composable
private fun PacketSlipScreen(
    onConnectClick: () -> Unit,
    onDisconnectClick: () -> Unit,
    onSwitchRouteClick: () -> Unit,
) {
    val uiState by TunnelState.state.collectAsState()
    val isBusy = uiState.phase == ConnectionPhase.SETTING_UP ||
        uiState.phase == ConnectionPhase.SCANNING ||
        uiState.phase == ConnectionPhase.CONNECTING
    val isConnected = uiState.phase == ConnectionPhase.CONNECTED

    var elapsedSec by remember(uiState.connectedSinceMs) { mutableLongStateOf(0L) }
    LaunchedEffect(uiState.connectedSinceMs, isConnected) {
        val started = uiState.connectedSinceMs
        if (isConnected && started != null) {
            while (true) {
                elapsedSec = ((System.currentTimeMillis() - started) / 1000L).coerceAtLeast(0L)
                delay(1000L)
            }
        } else {
            elapsedSec = 0L
        }
    }

    val accentColor by animateColorAsState(
        targetValue = when (uiState.phase) {
            ConnectionPhase.CONNECTED -> EmeraldActive
            ConnectionPhase.ERROR -> RedDanger
            ConnectionPhase.SETTING_UP, ConnectionPhase.SCANNING, ConnectionPhase.CONNECTING -> PrimaryBlueGlow
            ConnectionPhase.DISCONNECTED -> TextMuted
        },
        animationSpec = tween(350),
        label = "accent",
    )

    Surface(
        modifier = Modifier.fillMaxSize(),
        color = BgCanvas,
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .statusBarsPadding()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 16.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            // Header
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Image(
                        painter = painterResource(id = R.drawable.packetslip_logo),
                        contentDescription = "PacketSlip",
                        modifier = Modifier
                            .size(34.dp)
                            .clip(RoundedCornerShape(8.dp)),
                    )
                    Column {
                        Text(
                            text = "PacketSlip",
                            color = TextPrimary,
                            fontSize = 19.sp,
                            fontWeight = FontWeight.Bold,
                            letterSpacing = (-0.3).sp,
                        )
                        Text(
                            text = "Online Tunnel",
                            color = TextSecondary,
                            fontSize = 12.sp,
                        )
                    }
                }

                StatusPill(
                    text = if (uiState.isSetupComplete) "Setup Ready" else "First-Time Setup",
                    dotColor = if (uiState.isSetupComplete) EmeraldActive else AmberWarn,
                )
            }

            // Main Hero Card
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(24.dp),
                color = CardSurface,
                border = BorderStroke(1.dp, if (isConnected) EmeraldActive.copy(alpha = 0.45f) else CardBorder),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(
                            Brush.verticalGradient(
                                listOf(
                                    accentColor.copy(alpha = 0.12f),
                                    Color.Transparent,
                                ),
                            ),
                        )
                        .padding(horizontal = 24.dp, vertical = 28.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    // Status Ring
                    Box(
                        modifier = Modifier
                            .size(92.dp)
                            .clip(CircleShape)
                            .background(accentColor.copy(alpha = 0.14f))
                            .border(2.dp, accentColor.copy(alpha = 0.65f), CircleShape),
                        contentAlignment = Alignment.Center,
                    ) {
                        if (isBusy) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(38.dp),
                                color = PrimaryBlueGlow,
                                strokeWidth = 3.dp,
                            )
                        } else {
                            Image(
                                painter = painterResource(id = R.drawable.packetslip_logo),
                                contentDescription = null,
                                modifier = Modifier.size(48.dp),
                            )
                        }
                    }

                    Spacer(modifier = Modifier.height(18.dp))

                    Text(
                        text = when (uiState.phase) {
                            ConnectionPhase.CONNECTED -> "Connected"
                            ConnectionPhase.SETTING_UP -> "Setting Up..."
                            ConnectionPhase.SCANNING -> "Finding Route..."
                            ConnectionPhase.CONNECTING -> "Connecting..."
                            ConnectionPhase.ERROR -> "Connection Failed"
                            ConnectionPhase.DISCONNECTED ->
                                if (uiState.isSetupComplete) "Ready to Connect" else "One-Time Setup"
                        },
                        color = TextPrimary,
                        fontSize = 24.sp,
                        fontWeight = FontWeight.Bold,
                    )

                    Spacer(modifier = Modifier.height(6.dp))

                    Text(
                        text = uiState.statusDetail,
                        color = TextSecondary,
                        fontSize = 14.sp,
                        textAlign = TextAlign.Center,
                    )

                    if (isConnected) {
                        Spacer(modifier = Modifier.height(18.dp))
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceEvenly,
                        ) {
                            MetricTile(
                                label = "Latency",
                                value = uiState.latencyMs?.let { "${it} ms" } ?: "--",
                            )
                            MetricTile(
                                label = "Session",
                                value = formatDuration(elapsedSec),
                            )
                            MetricTile(
                                label = "Traffic",
                                value = "${formatBytes(uiState.rxBytes)} ↓",
                            )
                        }
                    }

                    if (!uiState.errorMessage.isNullOrBlank()) {
                        Spacer(modifier = Modifier.height(14.dp))
                        Surface(
                            shape = RoundedCornerShape(12.dp),
                            color = RedDanger.copy(alpha = 0.12f),
                            border = BorderStroke(1.dp, RedDanger.copy(alpha = 0.35f)),
                        ) {
                            Text(
                                text = uiState.errorMessage!!,
                                color = Color(0xFFFCA5A5),
                                fontSize = 13.sp,
                                textAlign = TextAlign.Center,
                                modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                            )
                        }
                    }

                    Spacer(modifier = Modifier.height(22.dp))

                    Button(
                        onClick = {
                            if (isConnected || isBusy) onDisconnectClick() else onConnectClick()
                        },
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(54.dp),
                        shape = RoundedCornerShape(16.dp),
                        colors = ButtonDefaults.buttonColors(
                            containerColor = when {
                                isConnected -> Color(0xFF1F2937)
                                isBusy -> Color(0xFF1E293B)
                                else -> PrimaryBlue
                            },
                            contentColor = Color.White,
                        ),
                    ) {
                        Text(
                            text = when {
                                isConnected -> "Disconnect"
                                isBusy -> "Cancel"
                                !uiState.isSetupComplete -> "Setup & Connect"
                                else -> "Connect"
                            },
                            fontSize = 16.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }

                    if (isConnected) {
                        Spacer(modifier = Modifier.height(6.dp))
                        TextButton(onClick = onSwitchRouteClick) {
                            Text(
                                text = "Switch to faster route",
                                color = PrimaryBlueGlow,
                                fontSize = 13.sp,
                                fontWeight = FontWeight.Medium,
                            )
                        }
                    }
                }
            }

            // First-Time Setup Hint Card (shown before setup completes)
            if (!uiState.isSetupComplete) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(18.dp),
                    color = AmberWarn.copy(alpha = 0.08f),
                    border = BorderStroke(1.dp, AmberWarn.copy(alpha = 0.28f)),
                ) {
                    Column(
                        modifier = Modifier.padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = "First-time setup tip",
                            color = Color(0xFFFCD34D),
                            fontSize = 14.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = "If your Wi-Fi blocks first-time setup, switch to Mobile Data for 5 seconds and tap Setup & Connect once. After that, PacketSlip works directly on Wi-Fi.",
                            color = TextSecondary,
                            fontSize = 13.sp,
                            lineHeight = 19.sp,
                        )
                    }
                }
            }

            // Coverage Card
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(20.dp),
                color = CardSurface,
                border = BorderStroke(1.dp, CardBorder),
            ) {
                Column(
                    modifier = Modifier.padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Text(
                        text = "COVERAGE",
                        color = TextMuted,
                        fontSize = 11.sp,
                        fontWeight = FontWeight.SemiBold,
                        letterSpacing = 1.sp,
                    )
                    CoverageRow("Discord & Voice", isConnected)
                    HorizontalDivider(color = CardBorder)
                    CoverageRow("Online Games", isConnected)
                    HorizontalDivider(color = CardBorder)
                    CoverageRow("Websites & Streaming", isConnected)
                }
            }
        }
    }

    if (uiState.needsHotspotDialog) {
        AlertDialog(
            onDismissRequest = { TunnelState.dismissHotspotDialog() },
            containerColor = CardSurface,
            titleContentColor = TextPrimary,
            textContentColor = TextSecondary,
            title = {
                Text(
                    text = "One-Time Setup Required",
                    fontWeight = FontWeight.Bold,
                )
            },
            text = {
                Text(
                    text = "This Wi-Fi network is blocking first-time setup.\n\n1. Switch to Mobile Data for 5 seconds.\n2. Tap Setup & Connect once.\n3. Switch back to Wi-Fi — PacketSlip will remember your setup permanently.",
                    lineHeight = 20.sp,
                )
            },
            confirmButton = {
                TextButton(onClick = { TunnelState.dismissHotspotDialog() }) {
                    Text("Got it", color = PrimaryBlueGlow, fontWeight = FontWeight.SemiBold)
                }
            },
        )
    }
}

@Composable
private fun StatusPill(text: String, dotColor: Color) {
    Surface(
        shape = RoundedCornerShape(50),
        color = CardSurface,
        border = BorderStroke(1.dp, CardBorder),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(7.dp)
                    .clip(CircleShape)
                    .background(dotColor),
            )
            Text(
                text = text,
                color = TextSecondary,
                fontSize = 12.sp,
                fontWeight = FontWeight.Medium,
            )
        }
    }
}

@Composable
private fun MetricTile(label: String, value: String) {
    Column(horizontalAlignment = Alignment.CenterHorizontally) {
        Text(
            text = value,
            color = TextPrimary,
            fontSize = 15.sp,
            fontWeight = FontWeight.SemiBold,
        )
        Spacer(modifier = Modifier.height(2.dp))
        Text(
            text = label,
            color = TextMuted,
            fontSize = 11.sp,
        )
    }
}

@Composable
private fun CoverageRow(name: String, active: Boolean) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(
            text = name,
            color = TextPrimary,
            fontSize = 14.sp,
            fontWeight = FontWeight.Medium,
        )
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(7.dp)
                    .clip(CircleShape)
                    .background(if (active) EmeraldActive else TextMuted),
            )
            Text(
                text = if (active) "Active" else "Standby",
                color = if (active) EmeraldActive else TextMuted,
                fontSize = 13.sp,
                fontWeight = FontWeight.Medium,
            )
        }
    }
}

private fun formatDuration(totalSec: Long): String {
    val h = totalSec / 3600
    val m = (totalSec % 3600) / 60
    val s = totalSec % 60
    return if (h > 0) "%d:%02d:%02d".format(h, m, s) else "%02d:%02d".format(m, s)
}

private fun formatBytes(bytes: Long): String {
    return when {
        bytes < 1024L -> "${bytes} B"
        bytes < 1024L * 1024L -> "%.1f KB".format(bytes / 1024.0)
        bytes < 1024L * 1024L * 1024L -> "%.1f MB".format(bytes / (1024.0 * 1024.0))
        else -> "%.2f GB".format(bytes / (1024.0 * 1024.0 * 1024.0))
    }
}
