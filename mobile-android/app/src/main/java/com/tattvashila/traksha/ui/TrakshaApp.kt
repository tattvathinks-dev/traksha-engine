package com.tattvashila.traksha.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.lifecycle.viewmodel.compose.viewModel
import com.tattvashila.traksha.ui.screens.MissionControlHomeScreen
import com.tattvashila.traksha.ui.screens.OtpAndLegalOnboardingScreen
import com.tattvashila.traksha.ui.screens.PermissionFirewallScreen
import com.tattvashila.traksha.ui.screens.GeoProofRadarScreen
import com.tattvashila.traksha.ui.screens.TrakshaArchiveScreen
import com.tattvashila.traksha.ui.screens.VoiceStudioScreen

private enum class AppRoute {
    PERMISSION_FIREWALL,
    ONBOARDING,
    HOME,
    GEO_RADAR,
    VOICE_STUDIO,
    ARCHIVE,
}

@Composable
fun TrakshaApp(viewModel: AppViewModel = viewModel()) {
    val state by viewModel.state.collectAsState()
    var route by androidx.compose.runtime.remember {
        androidx.compose.runtime.mutableStateOf(AppRoute.PERMISSION_FIREWALL)
    }

    when (route) {
        AppRoute.PERMISSION_FIREWALL -> PermissionFirewallScreen(
            onContinue = { route = AppRoute.ONBOARDING },
        )
        AppRoute.ONBOARDING -> OtpAndLegalOnboardingScreen(
            state = state,
            onVerifyOtp = viewModel::verifyOtp,
            onSignAssignment = viewModel::signAssignment,
            onDismissMessage = viewModel::dismissMessage,
            onAssignmentSigned = { route = AppRoute.HOME },
        )
        AppRoute.HOME -> MissionControlHomeScreen(
            state = state,
            onOpenArchive = {
                viewModel.refreshArchive()
                route = AppRoute.ARCHIVE
            },
            onOpenGeoRadar = {
                viewModel.refreshArchive()
                route = AppRoute.GEO_RADAR
            },
            onOpenVoiceStudio = {
                viewModel.refreshArchive()
                route = AppRoute.VOICE_STUDIO
            },
            onRefreshWallet = viewModel::refreshWallet,
            onRequestPayout = viewModel::requestPayout,
            onSetGeoProofEnabled = viewModel::setGeoProofEnabled,
            onSetVoiceStudioEnabled = viewModel::setVoiceStudioEnabled,
            onSetNightComputeEnabled = viewModel::setNightComputeEnabled,
            onDismissMessage = viewModel::dismissMessage,
        )
        AppRoute.GEO_RADAR -> GeoProofRadarScreen(
            state = state,
            onBack = { route = AppRoute.HOME },
            onLoadNearbyMissions = viewModel::loadNearbyGeoMissions,
            onSubmitProof = viewModel::submitGeoProof,
            onDismissMessage = viewModel::dismissMessage,
        )
        AppRoute.VOICE_STUDIO -> VoiceStudioScreen(
            state = state,
            onBack = { route = AppRoute.HOME },
            onLoadPrompts = viewModel::loadVoicePrompts,
            onSubmitClip = viewModel::submitVoiceClip,
            onDismissMessage = viewModel::dismissMessage,
        )
        AppRoute.ARCHIVE -> TrakshaArchiveScreen(
            receipts = state.receipts,
            voiceSubmissions = state.voiceSubmissions,
            geoProofs = state.geoProofAudits,
            wasmLogs = state.wasmLogs,
            loading = state.archiveLoading,
            error = state.archiveError,
            onRefresh = viewModel::refreshArchive,
            onDismissError = viewModel::dismissArchiveError,
            onBack = { route = AppRoute.HOME },
        )
    }
}
