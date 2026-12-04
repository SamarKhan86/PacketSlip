package com.packetslip.app

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

enum class ConnectionPhase {
    DISCONNECTED,
    SETTING_UP,
    SCANNING,
    CONNECTING,
    CONNECTED,
    ERROR,
}

data class TunnelUiState(
    val phase: ConnectionPhase = ConnectionPhase.DISCONNECTED,
    val statusDetail: String = "Tap Connect to route all apps & games",
    val latencyMs: Long? = null,
    val rxBytes: Long = 0L,
    val txBytes: Long = 0L,
    val connectedSinceMs: Long? = null,
    val isSetupComplete: Boolean = false,
    val needsHotspotDialog: Boolean = false,
    val errorMessage: String? = null,
)

object TunnelState {
    private val _state = MutableStateFlow(TunnelUiState())
    val state: StateFlow<TunnelUiState> = _state.asStateFlow()

    fun update(transform: (TunnelUiState) -> TunnelUiState) {
        _state.update(transform)
    }

    fun dismissHotspotDialog() {
        _state.update { it.copy(needsHotspotDialog = false) }
    }

    fun clearError() {
        _state.update {
            if (it.phase == ConnectionPhase.ERROR) {
                it.copy(
                    phase = ConnectionPhase.DISCONNECTED,
                    statusDetail = "Tap Connect to route all apps & games",
                    errorMessage = null,
                )
            } else {
                it.copy(errorMessage = null)
            }
        }
    }
}
