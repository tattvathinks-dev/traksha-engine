package com.tattvashila.traksha.data.repository

import com.tattvashila.traksha.data.api.IntegrityTokenProvider
import com.tattvashila.traksha.data.api.ArchiveFeedResponse
import com.tattvashila.traksha.data.api.GeoMission
import com.tattvashila.traksha.data.api.GeoProofSubmitRequest
import com.tattvashila.traksha.data.api.GeoProofSubmitResponse
import com.tattvashila.traksha.data.api.ComputeJob
import com.tattvashila.traksha.data.api.ComputeJobSubmitRequest
import com.tattvashila.traksha.data.api.ComputeJobSubmitResponse
import com.tattvashila.traksha.data.api.LegalReceipt
import com.tattvashila.traksha.data.api.PayoutReceipt
import com.tattvashila.traksha.data.api.SignAssignmentRequest
import com.tattvashila.traksha.data.api.TrakshaApi
import com.tattvashila.traksha.data.api.VoiceClipSubmitRequest
import com.tattvashila.traksha.data.api.VoiceClipSubmitResponse
import com.tattvashila.traksha.data.api.VoicePrompt
import com.tattvashila.traksha.data.api.VerifyOtpRequest
import com.tattvashila.traksha.data.api.WalletLedgerResponse
import com.tattvashila.traksha.data.api.WalletWithdrawalRequest

class TrakshaRepository(
    private val api: TrakshaApi,
    private val integrityTokenProvider: IntegrityTokenProvider,
) {
    suspend fun verifyOtp(phone: String, otp: String, deviceHardwareId: String) =
        api.verifyOtp(
            VerifyOtpRequest(
                phone = phone,
                otp = otp,
                deviceHardwareId = deviceHardwareId,
                playIntegrityToken = integrityTokenProvider.getToken(),
            ),
        )

    suspend fun signAssignment(
        userId: String,
        commercialItemUuid: String,
        consentVoiceprintBase64: String,
    ): LegalReceipt {
        return api.signAssignment(
            SignAssignmentRequest(
                userId = userId,
                commercialItemUuid = commercialItemUuid,
                consentVoiceprintBase64 = consentVoiceprintBase64,
                playIntegrityToken = integrityTokenProvider.getToken(),
            ),
        )
    }

    suspend fun walletLedger(): WalletLedgerResponse = api.getWalletLedger()

    suspend fun requestPayout(amountPaise: Long, upiId: String): PayoutReceipt =
        api.withdrawToUpi(WalletWithdrawalRequest(amountPaise, upiId))

    suspend fun voicePrompts(): List<VoicePrompt> = api.getVoicePrompts().prompts

    suspend fun submitVoiceClip(request: VoiceClipSubmitRequest): VoiceClipSubmitResponse =
        api.submitVoiceClip(request)

    suspend fun archiveFeed(): ArchiveFeedResponse = api.getArchiveFeed()

    suspend fun nearbyGeoMissions(latitude: Double, longitude: Double): List<GeoMission> =
        api.getNearbyGeoMissions(latitude, longitude).missions

    suspend fun submitGeoProof(request: GeoProofSubmitRequest): GeoProofSubmitResponse =
        api.submitGeoProof(request)

    suspend fun availableComputeJobs(): List<ComputeJob> =
        api.getAvailableComputeJobs().jobs

    suspend fun submitComputeJob(request: ComputeJobSubmitRequest): ComputeJobSubmitResponse =
        api.submitComputeJob(request)
}
