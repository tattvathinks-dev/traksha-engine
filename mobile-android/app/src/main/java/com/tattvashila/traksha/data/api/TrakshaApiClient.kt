package com.tattvashila.traksha.data.api

import com.squareup.moshi.Json
import com.squareup.moshi.JsonAdapter
import com.squareup.moshi.JsonDataException
import com.squareup.moshi.Moshi
import com.squareup.moshi.kotlin.reflect.KotlinJsonAdapterFactory
import com.tattvashila.traksha.BuildConfig
import java.math.BigDecimal
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.logging.HttpLoggingInterceptor
import retrofit2.Retrofit
import retrofit2.converter.moshi.MoshiConverterFactory
import retrofit2.http.Body
import retrofit2.http.GET
import retrofit2.http.POST
import retrofit2.http.Query

data class VerifyOtpRequest(
    val phone: String,
    val otp: String,
    @Json(name = "device_hardware_id") val deviceHardwareId: String,
    @Json(name = "play_integrity_token") val playIntegrityToken: String,
)

data class VerifyOtpResponse(
    @Json(name = "user_id") val userId: String,
    @Json(name = "session_token") val sessionToken: String,
    @Json(name = "token_type") val tokenType: String,
    @Json(name = "expires_at") val expiresAt: String,
)

data class SignAssignmentRequest(
    @Json(name = "user_id") val userId: String,
    @Json(name = "commercial_item_uuid") val commercialItemUuid: String,
    @Json(name = "consent_voiceprint_base64") val consentVoiceprintBase64: String,
    @Json(name = "play_integrity_token") val playIntegrityToken: String,
)

data class LegalReceipt(
    @Json(name = "assignment_id") val assignmentId: String,
    @Json(name = "user_id") val userId: String,
    @Json(name = "commercial_item_uuid") val commercialItemUuid: String,
    @Json(name = "agreement_version") val agreementVersion: String,
    @Json(name = "otp_verified_at") val otpVerifiedAt: String,
    @Json(name = "client_ip") val clientIp: String,
    @Json(name = "play_integrity_token_hash") val playIntegrityTokenHash: String,
    @Json(name = "consent_voiceprint_uri") val consentVoiceprintUri: String,
    @Json(name = "signed_contract_sha256") val signedContractSha256: String,
    @Json(name = "created_at") val createdAt: String,
)

data class WalletPayoutRequest(
    @Json(name = "amount_inr") val amountInr: BigDecimal,
    @Json(name = "upi_vpa") val upiVpa: String,
)

data class WalletWithdrawalRequest(
    @Json(name = "amount_paise") val amountPaise: Long,
    @Json(name = "upi_id") val upiId: String,
)

data class PayoutReceipt(
    @Json(name = "payout_id") val payoutId: String,
    @Json(name = "utr_reference") val utrReference: String,
    val status: String,
    @Json(name = "amount_inr") val amountInr: String,
    @Json(name = "amount_paise") val amountPaise: Long,
    @Json(name = "upi_id_masked") val upiIdMasked: String,
    @Json(name = "remaining_balance_inr") val remainingBalanceInr: String,
    @Json(name = "created_at") val createdAt: String,
)

data class WalletEntry(
    val account: String,
    val direction: String,
    @Json(name = "amount_inr") val amountInr: String,
    @Json(name = "amount_paise") val amountPaise: Long,
)

data class WalletTransaction(
    @Json(name = "txn_id") val transactionId: String,
    @Json(name = "user_id") val userId: String,
    @Json(name = "engine_source") val engineSource: String,
    @Json(name = "amount_inr") val amountInr: String,
    @Json(name = "amount_paise") val amountPaise: Long,
    val status: String,
    @Json(name = "created_at") val createdAt: String,
    val entries: List<WalletEntry>,
    @Json(name = "utr_reference") val utrReference: String? = null,
    @Json(name = "upi_id_masked") val upiIdMasked: String? = null,
)

data class WalletLedgerResponse(
    @Json(name = "user_id") val userId: String,
    val ledger: List<WalletTransaction>,
)

data class VoicePrompt(
    @Json(name = "prompt_id") val promptId: String,
    @Json(name = "language_dialect") val languageDialect: String,
    @Json(name = "domain_category") val domainCategory: String,
    @Json(name = "prompt_text") val promptText: String,
    @Json(name = "payout_inr") val payoutInr: String,
)

data class VoiceClipSubmitRequest(
    @Json(name = "assignment_id") val assignmentId: String,
    @Json(name = "prompt_id") val promptId: String,
    @Json(name = "audio_base64") val audioBase64: String,
    @Json(name = "duration_seconds") val durationSeconds: Double,
    @Json(name = "snr_db") val snrDb: Double,
    @Json(name = "anti_deepfake_score") val antiDeepfakeScore: Double,
)

data class VoiceClipSubmitResponse(
    @Json(name = "clip_uuid") val clipUuid: String,
    val status: String,
    @Json(name = "duration_seconds") val durationSeconds: Double,
    @Json(name = "snr_db") val snrDb: Double,
    @Json(name = "anti_deepfake_score") val antiDeepfakeScore: Double,
    @Json(name = "audit_sha256") val auditSha256: String,
    @Json(name = "payout_transaction") val payoutTransaction: WalletTransaction,
)

data class VoiceSubmissionAudit(
    @Json(name = "assignment_id") val assignmentId: String,
    @Json(name = "clip_uuid") val clipUuid: String,
    @Json(name = "audio_sha256") val audioSha256: String,
    @Json(name = "audit_sha256") val auditSha256: String,
    @Json(name = "payout_txn_id") val payoutTransactionId: String,
    @Json(name = "payout_inr") val payoutInr: String,
    @Json(name = "submitted_at") val submittedAt: String,
)

data class SandboxStatusLog(
    @Json(name = "task_id") val taskId: String,
    @Json(name = "wasm_binary_sha256") val wasmBinarySha256: String,
    @Json(name = "consensus_status") val consensusStatus: String,
    @Json(name = "created_at") val createdAt: String,
    @Json(name = "assignment_id") val assignmentId: String = "",
    @Json(name = "proof_uuid") val proofUuid: String = "",
    @Json(name = "output_sha256") val outputSha256: String = "",
    @Json(name = "payout_txn_id") val payoutTransactionId: String = "",
    @Json(name = "payout_inr") val payoutInr: String = "",
)

data class ArchiveFeedResponse(
    @Json(name = "user_id") val userId: String,
    @Json(name = "ip_assignments") val ipAssignments: List<LegalReceipt>,
    @Json(name = "voice_submissions") val voiceSubmissions: List<VoiceSubmissionAudit>,
    @Json(name = "sandbox_status_logs") val sandboxStatusLogs: List<SandboxStatusLog>,
    @Json(name = "geo_proofs") val geoProofs: List<GeoProofAudit> = emptyList(),
)

data class GeoMission(
    @Json(name = "mission_id") val missionId: String,
    val category: String,
    val title: String,
    val description: String,
    val latitude: Double,
    val longitude: Double,
    @Json(name = "radius_meters") val radiusMeters: Int,
    @Json(name = "payout_inr") val payoutInr: String,
    @Json(name = "expires_at") val expiresAt: String,
    @Json(name = "distance_meters") val distanceMeters: Double,
)

data class GeoMissionsResponse(val missions: List<GeoMission>)

data class GeoProofSubmitRequest(
    @Json(name = "assignment_id") val assignmentId: String,
    @Json(name = "mission_id") val missionId: String,
    val latitude: Double,
    val longitude: Double,
    @Json(name = "accel_norm") val accelNorm: Double,
    @Json(name = "gyro_norm") val gyroNorm: Double,
    @Json(name = "image_sha256") val imageSha256: String,
    @Json(name = "pii_blurred") val piiBlurred: Boolean,
)

data class GeoProofSubmitResponse(
    @Json(name = "proof_uuid") val proofUuid: String,
    val status: String,
    @Json(name = "distance_meters") val distanceMeters: Double,
    @Json(name = "proof_sha256") val proofSha256: String,
    @Json(name = "payout_transaction") val payoutTransaction: WalletTransaction,
)

data class GeoProofAudit(
    @Json(name = "assignment_id") val assignmentId: String,
    @Json(name = "mission_id") val missionId: String,
    @Json(name = "proof_uuid") val proofUuid: String,
    @Json(name = "image_sha256") val imageSha256: String,
    @Json(name = "proof_sha256") val proofSha256: String,
    @Json(name = "payout_txn_id") val payoutTransactionId: String,
    @Json(name = "payout_inr") val payoutInr: String,
    @Json(name = "submitted_at") val submittedAt: String,
)

data class ComputeJob(
    @Json(name = "task_id") val taskId: String,
    @Json(name = "job_type") val jobType: String,
    val title: String,
    val description: String,
    @Json(name = "input_payload") val inputPayload: String,
    @Json(name = "expected_output_sha256") val expectedOutputSha256: String,
    @Json(name = "wasm_binary_sha256") val wasmBinarySha256: String,
    @Json(name = "requires_charging") val requiresCharging: Boolean,
    @Json(name = "min_battery_pct") val minBatteryPct: Int,
    @Json(name = "max_thermal_status") val maxThermalStatus: Int,
    @Json(name = "max_device_temp_c") val maxDeviceTempC: Double,
    @Json(name = "payout_inr") val payoutInr: String,
    @Json(name = "expires_at") val expiresAt: String,
)

data class ComputeJobsResponse(val jobs: List<ComputeJob>)

data class ComputeJobSubmitRequest(
    @Json(name = "assignment_id") val assignmentId: String,
    @Json(name = "task_id") val taskId: String,
    @Json(name = "output_sha256") val outputSha256: String,
    @Json(name = "is_charging") val isCharging: Boolean,
    @Json(name = "battery_pct") val batteryPct: Int,
    @Json(name = "thermal_status") val thermalStatus: Int,
    @Json(name = "device_temp_c") val deviceTempC: Double,
)

data class ComputeJobSubmitResponse(
    @Json(name = "proof_uuid") val proofUuid: String,
    @Json(name = "task_id") val taskId: String,
    val status: String,
    @Json(name = "output_sha256") val outputSha256: String,
    @Json(name = "wasm_binary_sha256") val wasmBinarySha256: String,
    @Json(name = "created_at") val createdAt: String,
    @Json(name = "payout_transaction") val payoutTransaction: WalletTransaction,
)

interface TrakshaApi {
    @POST("v1/auth/otp/verify")
    suspend fun verifyOtp(@Body request: VerifyOtpRequest): VerifyOtpResponse

    @POST("v1/legal/ip-assignment/sign")
    suspend fun signAssignment(@Body request: SignAssignmentRequest): LegalReceipt

    @GET("v1/wallet/ledger")
    suspend fun getWalletLedger(): WalletLedgerResponse

    @POST("v1/wallet/payout/upi")
    suspend fun requestUpiPayout(@Body request: WalletPayoutRequest): PayoutReceipt

    @POST("v1/wallet/withdraw")
    suspend fun withdrawToUpi(@Body request: WalletWithdrawalRequest): PayoutReceipt

    @GET("v1/voice/prompts")
    suspend fun getVoicePrompts(): VoicePromptsResponse

    @POST("v1/voice/clips/submit")
    suspend fun submitVoiceClip(@Body request: VoiceClipSubmitRequest): VoiceClipSubmitResponse

    @GET("v1/archive/feed")
    suspend fun getArchiveFeed(): ArchiveFeedResponse

    @GET("v1/geo/missions/nearby")
    suspend fun getNearbyGeoMissions(
        @Query("lat") latitude: Double,
        @Query("lng") longitude: Double,
    ): GeoMissionsResponse

    @POST("v1/geo/missions/submit")
    suspend fun submitGeoProof(@Body request: GeoProofSubmitRequest): GeoProofSubmitResponse

    @GET("v1/compute/jobs/available")
    suspend fun getAvailableComputeJobs(): ComputeJobsResponse

    @POST("v1/compute/jobs/submit")
    suspend fun submitComputeJob(@Body request: ComputeJobSubmitRequest): ComputeJobSubmitResponse
}

data class VoicePromptsResponse(val prompts: List<VoicePrompt>)

object TrakshaApiClient {
    private val sessionToken = AtomicReference<String?>(null)

    val api: TrakshaApi by lazy {
        val authInterceptor = Interceptor { chain ->
            val request = chain.request().newBuilder().apply {
                sessionToken.get()?.let { header("Authorization", "Bearer $it") }
            }.build()
            chain.proceed(request)
        }
        val loggingInterceptor = HttpLoggingInterceptor().apply {
            level = if (BuildConfig.DEBUG) HttpLoggingInterceptor.Level.BASIC
            else HttpLoggingInterceptor.Level.NONE
        }
        val client = OkHttpClient.Builder()
            .addInterceptor(authInterceptor)
            .addInterceptor(loggingInterceptor)
            .connectTimeout(15, TimeUnit.SECONDS)
            .readTimeout(20, TimeUnit.SECONDS)
            .build()
        val moshi = Moshi.Builder()
            .add(BigDecimal::class.java, BigDecimalAdapter())
            .addLast(KotlinJsonAdapterFactory())
            .build()

        Retrofit.Builder()
            .baseUrl(BuildConfig.API_BASE_URL)
            .client(client)
            .addConverterFactory(MoshiConverterFactory.create(moshi))
            .build()
            .create(TrakshaApi::class.java)
    }

    fun setSessionToken(token: String?) {
        sessionToken.set(token)
    }
}

private class BigDecimalAdapter : JsonAdapter<BigDecimal>() {
    override fun fromJson(reader: com.squareup.moshi.JsonReader): BigDecimal {
        val value = when (reader.peek()) {
            com.squareup.moshi.JsonReader.Token.NUMBER,
            com.squareup.moshi.JsonReader.Token.STRING -> reader.nextString()
            else -> throw JsonDataException("amount_inr must be a JSON number")
        }
        return value.toBigDecimalOrNull()
            ?: throw JsonDataException("amount_inr is not a valid decimal number")
    }

    override fun toJson(writer: com.squareup.moshi.JsonWriter, value: BigDecimal?) {
        if (value == null) {
            writer.nullValue()
        } else {
            writer.value(value)
        }
    }
}
