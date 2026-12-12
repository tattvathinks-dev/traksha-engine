package com.tattvashila.traksha.ui

import android.app.Application
import android.content.Intent
import android.content.IntentFilter
import android.os.BatteryManager
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.tattvashila.traksha.BuildConfig
import com.tattvashila.traksha.data.api.IntegrityTokenProvider
import com.tattvashila.traksha.data.api.IntegrityTokenProviderNotConfigured
import com.tattvashila.traksha.data.api.LegalReceipt
import com.tattvashila.traksha.data.api.LocalDevelopmentIntegrityTokenProvider
import com.tattvashila.traksha.data.api.TrakshaApiClient
import com.tattvashila.traksha.data.api.ComputeJobSubmitRequest
import com.tattvashila.traksha.data.api.GeoMission
import com.tattvashila.traksha.data.api.GeoProofAudit
import com.tattvashila.traksha.data.api.GeoProofSubmitRequest
import com.tattvashila.traksha.data.api.VoiceClipSubmitRequest
import com.tattvashila.traksha.data.api.VoicePrompt
import com.tattvashila.traksha.data.api.VoiceSubmissionAudit
import com.tattvashila.traksha.data.compute.NightComputeSandbox
import com.tattvashila.traksha.data.repository.TrakshaRepository
import java.io.IOException
import java.math.BigDecimal
import java.math.RoundingMode
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.json.JSONObject
import retrofit2.HttpException

data class WasmExecutionLog(
    val id: String,
    val taskId: String,
    val status: String,
    val wasmSha256: String,
    val createdAt: String,
    val proofUuid: String = "",
    val assignmentId: String = "",
    val outputSha256: String = "",
    val payoutInr: String = "",
)

private data class ComputeDeviceState(
    val isCharging: Boolean,
    val batteryPct: Int,
    val thermalStatus: Int,
    val deviceTempC: Double,
)

data class TrakshaUiState(
    val userId: String? = null,
    val otpVerified: Boolean = false,
    val verifyingOtp: Boolean = false,
    val signingAssignment: Boolean = false,
    val receipts: List<LegalReceipt> = emptyList(),
    val walletBalancePaise: Long = 0,
    val walletLoading: Boolean = false,
    val payoutLoading: Boolean = false,
    val geoProofEnabled: Boolean = false,
    val voiceStudioEnabled: Boolean = false,
    val nightComputeEnabled: Boolean = false,
    val nightComputeRunning: Boolean = false,
    val wasmLogs: List<WasmExecutionLog> = emptyList(),
    val voicePrompts: List<VoicePrompt> = emptyList(),
    val voicePromptsLoading: Boolean = false,
    val voiceSubmitting: Boolean = false,
    val voiceSubmissions: List<VoiceSubmissionAudit> = emptyList(),
    val geoMissions: List<GeoMission> = emptyList(),
    val geoMissionsLoading: Boolean = false,
    val geoSubmitting: Boolean = false,
    val geoProofAudits: List<GeoProofAudit> = emptyList(),
    val archiveLoading: Boolean = false,
    val archiveError: String? = null,
    val message: String? = null,
)

class AppViewModel(application: Application) : AndroidViewModel(application) {
    private val integrityTokenProvider: IntegrityTokenProvider =
        if (BuildConfig.DEBUG) LocalDevelopmentIntegrityTokenProvider()
        else IntegrityTokenProviderNotConfigured()
    private val repository = TrakshaRepository(TrakshaApiClient.api, integrityTokenProvider)
    private val mutableState = MutableStateFlow(TrakshaUiState())
    val state: StateFlow<TrakshaUiState> = mutableState.asStateFlow()

    fun verifyOtp(phone: String, otp: String) {
        if (phone.isBlank() || otp.length != 6) {
            mutableState.update { it.copy(message = "Enter your phone number and the 6-digit OTP.") }
            return
        }
        if (mutableState.value.verifyingOtp) return

        viewModelScope.launch {
            mutableState.update { it.copy(verifyingOtp = true, message = null) }
            try {
                val deviceId = Settings.Secure.getString(
                    getApplication<Application>().contentResolver,
                    Settings.Secure.ANDROID_ID,
                ) ?: error("This device did not provide an Android ID.")
                val result = repository.verifyOtp(phone.trim(), otp, deviceId)
                TrakshaApiClient.setSessionToken(result.sessionToken)
                mutableState.update {
                    it.copy(
                        userId = result.userId,
                        otpVerified = true,
                        verifyingOtp = false,
                        message = null,
                    )
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                mutableState.update {
                    it.copy(verifyingOtp = false, message = error.toDisplayMessage())
                }
            }
        }
    }

    fun signAssignment(commercialItemUuid: String, voiceprintBase64: String) {
        val userId = mutableState.value.userId
        if (userId == null) {
            mutableState.update { it.copy(message = "Verify your phone number before signing.") }
            return
        }
        if (!UUID_PATTERN.matches(commercialItemUuid)) {
            mutableState.update { it.copy(message = "Enter the UUID provided for your accepted commercial item.") }
            return
        }
        if (voiceprintBase64.isBlank()) {
            mutableState.update { it.copy(message = "Record the 10-second consent voice-print before signing.") }
            return
        }

        viewModelScope.launch {
            mutableState.update { it.copy(signingAssignment = true, message = null) }
            try {
                val receipt = repository.signAssignment(userId, commercialItemUuid, voiceprintBase64)
                mutableState.update {
                    it.copy(signingAssignment = false, receipts = it.receipts + receipt)
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                mutableState.update {
                    it.copy(signingAssignment = false, message = error.toDisplayMessage())
                }
            }
        }
    }

    fun refreshWallet() {
        if (mutableState.value.userId == null || mutableState.value.walletLoading) return
        viewModelScope.launch {
            mutableState.update { it.copy(walletLoading = true) }
            try {
                val response = repository.walletLedger()
                val balance = response.ledger.sumOf { transaction ->
                    transaction.entries
                        .filter { it.account == "USER:${response.userId}" }
                        .sumOf { entry ->
                            when {
                                entry.direction == "CREDIT" && transaction.status == "CLEARED" ->
                                    entry.amountPaise
                                entry.direction == "DEBIT" &&
                                    transaction.engineSource == "PAYOUT" &&
                                    transaction.status in setOf("PENDING", "PROCESSING", "CLEARED", "PAID") ->
                                    -entry.amountPaise
                                else -> 0L
                            }
                        }
                }
                mutableState.update {
                    it.copy(walletLoading = false, walletBalancePaise = balance)
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                mutableState.update {
                    it.copy(walletLoading = false, message = error.toDisplayMessage())
                }
            }
        }
    }

    fun requestPayout(amountText: String, upiVpa: String) {
        val amount = try {
            BigDecimal(amountText).setScale(2, RoundingMode.UNNECESSARY)
        } catch (_: NumberFormatException) {
            mutableState.update { it.copy(message = "Enter a valid withdrawal amount.") }
            return
        } catch (_: ArithmeticException) {
            mutableState.update { it.copy(message = "Withdrawal amounts can have at most two decimal places.") }
            return
        }
        val amountPaise = try {
            amount.movePointRight(2).longValueExact()
        } catch (_: ArithmeticException) {
            mutableState.update { it.copy(message = "Withdrawal amount is out of range.") }
            return
        }
        if (amountPaise < MINIMUM_PAYOUT_PAISE || upiVpa.isBlank()) {
            mutableState.update {
                it.copy(message = "Withdrawals start at ₹5.00. Enter a valid UPI ID.")
            }
            return
        }
        if (amountPaise > mutableState.value.walletBalancePaise) {
            mutableState.update { it.copy(message = "Withdrawal amount exceeds your available balance.") }
            return
        }
        if (mutableState.value.payoutLoading) return

        viewModelScope.launch {
            mutableState.update { it.copy(payoutLoading = true, message = null) }
            try {
                val receipt = repository.requestPayout(amountPaise, upiVpa.trim())
                val remainingBalancePaise = BigDecimal(receipt.remainingBalanceInr)
                    .movePointRight(2)
                    .longValueExact()
                mutableState.update {
                    it.copy(
                        payoutLoading = false,
                        walletBalancePaise = remainingBalancePaise,
                        message = if (receipt.status == "CLEARED") {
                            "Withdrawal cleared • ${receipt.upiIdMasked} • mock UTR ${receipt.utrReference}"
                        } else {
                            "Withdrawal processing • ${receipt.upiIdMasked} • reference ${receipt.payoutId}"
                        },
                    )
                }
                refreshWallet()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                mutableState.update {
                    it.copy(payoutLoading = false, message = error.toDisplayMessage())
                }
            }
        }
    }

    fun loadVoicePrompts() {
        if (mutableState.value.voicePromptsLoading) return
        viewModelScope.launch {
            mutableState.update { it.copy(voicePromptsLoading = true, message = null) }
            try {
                val prompts = repository.voicePrompts()
                mutableState.update {
                    it.copy(voicePrompts = prompts, voicePromptsLoading = false)
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                mutableState.update {
                    it.copy(voicePromptsLoading = false, message = error.toDisplayMessage())
                }
            }
        }
    }

    fun submitVoiceClip(
        assignmentId: String,
        promptId: String,
        audioBase64: String,
        durationSeconds: Double,
    ) {
        if (!BuildConfig.DEBUG) {
            mutableState.update {
                it.copy(message = "Trusted voice quality scoring is not configured for this release build.")
            }
            return
        }
        if (mutableState.value.receipts.none { it.assignmentId == assignmentId }) {
            mutableState.update {
                it.copy(message = "Sign an IP assignment before submitting a voice clip.")
            }
            return
        }
        if (mutableState.value.voiceSubmitting) return

        viewModelScope.launch {
            mutableState.update { it.copy(voiceSubmitting = true, message = null) }
            try {
                val result = repository.submitVoiceClip(
                    VoiceClipSubmitRequest(
                        assignmentId = assignmentId,
                        promptId = promptId,
                        audioBase64 = audioBase64,
                        durationSeconds = durationSeconds,
                        snrDb = 20.0,
                        antiDeepfakeScore = 0.90,
                    ),
                )
                val userId = mutableState.value.userId
                val creditedPaise = result.payoutTransaction.entries
                    .filter { it.account == "USER:$userId" && it.direction == "CREDIT" }
                    .sumOf { it.amountPaise }
                mutableState.update {
                    it.copy(
                        voiceSubmitting = false,
                        walletBalancePaise = it.walletBalancePaise + creditedPaise,
                        message = "Clip accepted • +₹${result.payoutTransaction.amountInr}",
                    )
                }
                refreshWallet()
                refreshArchive()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                mutableState.update {
                    it.copy(voiceSubmitting = false, message = error.toDisplayMessage())
                }
            }
        }
    }

    fun loadNearbyGeoMissions(latitude: Double, longitude: Double) {
        if (mutableState.value.geoMissionsLoading) return
        viewModelScope.launch {
            mutableState.update { it.copy(geoMissionsLoading = true, message = null) }
            try {
                val missions = repository.nearbyGeoMissions(latitude, longitude)
                mutableState.update {
                    it.copy(geoMissions = missions, geoMissionsLoading = false)
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                mutableState.update {
                    it.copy(geoMissionsLoading = false, message = error.toDisplayMessage())
                }
            }
        }
    }

    fun submitGeoProof(
        assignmentId: String,
        missionId: String,
        latitude: Double,
        longitude: Double,
        accelNorm: Double,
        gyroNorm: Double,
        imageSha256: String,
        piiBlurred: Boolean,
    ) {
        val current = mutableState.value
        if (current.userId == null || current.receipts.none { it.assignmentId == assignmentId }) {
            mutableState.update {
                it.copy(message = "Sign an IP assignment before submitting geo proof.")
            }
            return
        }
        if (current.geoMissions.none { it.missionId == missionId }) {
            mutableState.update {
                it.copy(message = "Choose an active nearby mission before submitting.")
            }
            return
        }
        if (!IMAGE_SHA256_PATTERN.matches(imageSha256) || !piiBlurred) {
            mutableState.update {
                it.copy(message = "Capture a proof image and confirm it contains no unblurred personal information.")
            }
            return
        }
        if (current.geoSubmitting) return

        viewModelScope.launch {
            mutableState.update { it.copy(geoSubmitting = true, message = null) }
            try {
                val result = repository.submitGeoProof(
                    GeoProofSubmitRequest(
                        assignmentId = assignmentId,
                        missionId = missionId,
                        latitude = latitude,
                        longitude = longitude,
                        accelNorm = accelNorm,
                        gyroNorm = gyroNorm,
                        imageSha256 = imageSha256,
                        piiBlurred = piiBlurred,
                    ),
                )
                val userId = mutableState.value.userId
                val creditedPaise = result.payoutTransaction.entries
                    .filter { it.account == "USER:$userId" && it.direction == "CREDIT" }
                    .sumOf { it.amountPaise }
                mutableState.update {
                    it.copy(
                        geoSubmitting = false,
                        walletBalancePaise = it.walletBalancePaise + creditedPaise,
                        message = "Geo proof accepted • +₹${result.payoutTransaction.amountInr}",
                    )
                }
                refreshWallet()
                refreshArchive()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                mutableState.update {
                    it.copy(geoSubmitting = false, message = error.toDisplayMessage())
                }
            }
        }
    }

    fun refreshArchive() {
        if (mutableState.value.userId == null || mutableState.value.archiveLoading) return
        viewModelScope.launch {
            mutableState.update { it.copy(archiveLoading = true, archiveError = null) }
            try {
                val feed = repository.archiveFeed()
                mutableState.update {
                    it.copy(
                        archiveLoading = false,
                        archiveError = null,
                        receipts = feed.ipAssignments,
                        voiceSubmissions = feed.voiceSubmissions,
                        geoProofAudits = feed.geoProofs,
                        wasmLogs = feed.sandboxStatusLogs.map { log ->
                            WasmExecutionLog(
                                id = log.proofUuid.ifBlank { log.taskId },
                                taskId = log.taskId,
                                status = log.consensusStatus,
                                wasmSha256 = log.wasmBinarySha256,
                                createdAt = log.createdAt,
                                proofUuid = log.proofUuid,
                                assignmentId = log.assignmentId,
                                outputSha256 = log.outputSha256,
                                payoutInr = log.payoutInr,
                            )
                        },
                    )
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                mutableState.update {
                    it.copy(archiveLoading = false, archiveError = error.toDisplayMessage())
                }
            }
        }
    }

    fun dismissArchiveError() {
        mutableState.update { it.copy(archiveError = null) }
    }

    fun dismissMessage() {
        mutableState.update { it.copy(message = null) }
    }

    fun setGeoProofEnabled(enabled: Boolean) {
        mutableState.update { it.copy(geoProofEnabled = enabled) }
    }

    fun setVoiceStudioEnabled(enabled: Boolean) {
        mutableState.update { it.copy(voiceStudioEnabled = enabled) }
    }

    fun setNightComputeEnabled(enabled: Boolean) {
        val wasEnabled = mutableState.value.nightComputeEnabled
        mutableState.update { it.copy(nightComputeEnabled = enabled) }
        if (enabled && !wasEnabled) runNightComputeJob()
    }

    private fun runNightComputeJob() {
        val current = mutableState.value
        if (current.nightComputeRunning) return
        val userId = current.userId
        val receipt = current.receipts.firstOrNull { candidate ->
            current.wasmLogs.none { it.assignmentId == candidate.assignmentId }
        }
        if (userId == null || receipt == null) {
            mutableState.update {
                it.copy(
                    nightComputeEnabled = false,
                    message = if (userId == null) {
                        "Verify your account before enabling Night Compute."
                    } else {
                        "Sign an unused IP assignment before starting another compute job."
                    },
                )
            }
            return
        }
        val device = try {
            readComputeDeviceState()
        } catch (error: Exception) {
            mutableState.update {
                it.copy(
                    nightComputeEnabled = false,
                    message = error.message ?: "Could not read device charging and thermal state.",
                )
            }
            return
        }
        if (device == null || !device.isCharging || device.batteryPct !in 40..100 ||
            device.thermalStatus !in 0..2 || device.deviceTempC !in 0.0..40.0
        ) {
            mutableState.update {
                it.copy(
                    nightComputeEnabled = false,
                    message = "Night Compute waits for charging, battery ≥40%, safe thermals, and temperature ≤40°C.",
                )
            }
            return
        }

        mutableState.update { it.copy(nightComputeRunning = true, message = "Preparing a safe local compute job…") }
        viewModelScope.launch {
            try {
                val job = repository.availableComputeJobs().firstOrNull()
                if (job == null) {
                    mutableState.update {
                        it.copy(
                            nightComputeEnabled = false,
                            nightComputeRunning = false,
                            message = "No compute jobs are currently available.",
                        )
                    }
                    return@launch
                }
                if ((job.requiresCharging && !device.isCharging) ||
                    device.batteryPct < job.minBatteryPct ||
                    device.thermalStatus !in 0..job.maxThermalStatus ||
                    device.deviceTempC !in 0.0..job.maxDeviceTempC
                ) {
                    mutableState.update {
                        it.copy(
                            nightComputeEnabled = false,
                            nightComputeRunning = false,
                            message = "Device state does not meet this job’s safety thresholds.",
                        )
                    }
                    return@launch
                }
                val outputSha256 = NightComputeSandbox.execute(job)
                if (!outputSha256.equals(job.expectedOutputSha256, ignoreCase = true)) {
                    mutableState.update {
                        it.copy(
                            nightComputeEnabled = false,
                            nightComputeRunning = false,
                            message = "Local compute benchmark verification failed; no result was submitted.",
                        )
                    }
                    return@launch
                }
                if (!mutableState.value.nightComputeEnabled) {
                    mutableState.update {
                        it.copy(nightComputeEnabled = false, nightComputeRunning = false, message = "Night Compute was turned off before submission.")
                    }
                    return@launch
                }
                val result = repository.submitComputeJob(
                    ComputeJobSubmitRequest(
                        assignmentId = receipt.assignmentId,
                        taskId = job.taskId,
                        outputSha256 = outputSha256,
                        isCharging = device.isCharging,
                        batteryPct = device.batteryPct,
                        thermalStatus = device.thermalStatus,
                        deviceTempC = device.deviceTempC,
                    ),
                )
                val creditedPaise = result.payoutTransaction.entries
                    .filter { it.account == "USER:$userId" && it.direction == "CREDIT" }
                    .sumOf { it.amountPaise }
                mutableState.update {
                    it.copy(
                        nightComputeRunning = false,
                        walletBalancePaise = it.walletBalancePaise + creditedPaise,
                        wasmLogs = it.wasmLogs + WasmExecutionLog(
                            id = result.proofUuid,
                            taskId = result.taskId,
                            status = result.status,
                            wasmSha256 = result.wasmBinarySha256,
                            createdAt = result.createdAt,
                            proofUuid = result.proofUuid,
                            assignmentId = receipt.assignmentId,
                            outputSha256 = result.outputSha256,
                            payoutInr = result.payoutTransaction.amountInr,
                        ),
                        message = "Sandbox job verified • +₹${result.payoutTransaction.amountInr}",
                    )
                }
                refreshWallet()
                refreshArchive()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                mutableState.update {
                    it.copy(nightComputeEnabled = false, nightComputeRunning = false, message = error.toDisplayMessage())
                }
            }
        }
    }

    @Suppress("DEPRECATION")
    private fun readComputeDeviceState(): ComputeDeviceState? {
        val application = getApplication<Application>()
        val battery = application.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED)) ?: return null
        val level = battery.getIntExtra(BatteryManager.EXTRA_LEVEL, -1)
        val scale = battery.getIntExtra(BatteryManager.EXTRA_SCALE, -1)
        val status = battery.getIntExtra(BatteryManager.EXTRA_STATUS, -1)
        val plugged = battery.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0)
        val temperatureTenths = battery.getIntExtra(BatteryManager.EXTRA_TEMPERATURE, -1)
        if (level < 0 || scale <= 0 || temperatureTenths < 0) return null
        val batteryPct = (level * 100) / scale
        val deviceTempC = temperatureTenths / 10.0
        val isCharging = status == BatteryManager.BATTERY_STATUS_CHARGING ||
            (status == BatteryManager.BATTERY_STATUS_FULL && plugged != 0)
        val thermalStatus = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            val powerManager = application.getSystemService(PowerManager::class.java)
                ?: return null
            powerManager.currentThermalStatus
        } else {
            when {
                deviceTempC <= 37.0 -> 0
                deviceTempC <= 39.0 -> 1
                deviceTempC <= 40.0 -> 2
                else -> 3
            }
        }
        return ComputeDeviceState(isCharging, batteryPct, thermalStatus, deviceTempC)
    }

    private fun Throwable.toDisplayMessage(): String {
        if (this is HttpException) {
            val body = response()?.errorBody()?.string()
            val detail = body?.let {
                runCatching { JSONObject(it).optString("message") }.getOrNull()
            }.orEmpty()
            if (detail.isNotBlank()) return detail
            return "The server returned HTTP ${code()}."
        }
        return when (this) {
            is IOException -> "Could not reach Traksha. Check your connection and try again."
            else -> message?.takeIf { it.isNotBlank() } ?: "The request could not be completed."
        }
    }

    private companion object {
        const val MINIMUM_PAYOUT_PAISE = 500L
        val UUID_PATTERN = Regex("^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$")
        val IMAGE_SHA256_PATTERN = Regex("^[a-fA-F0-9]{64}$")
    }
}
