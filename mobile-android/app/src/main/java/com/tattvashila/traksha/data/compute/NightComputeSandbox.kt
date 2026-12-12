package com.tattvashila.traksha.data.compute

import com.tattvashila.traksha.data.api.ComputeJob
import java.security.MessageDigest
import java.util.Locale

object NightComputeSandbox {
    fun execute(job: ComputeJob): String {
        val normalized = job.inputPayload.trim()
        val output = when (job.jobType) {
            "REGIONAL_OCR_VERIFY" ->
                "OCR_VERIFIED:${normalized.uppercase(Locale.ROOT)}"
            "PHONETIC_CHECKSUM_BATCH" -> {
                val inputDigest = sha256(normalized.lowercase(Locale.ROOT))
                "PHONETIC_SHA256:$inputDigest"
            }
            else -> error("Unsupported deterministic compute kernel: ${job.jobType}")
        }
        return sha256(output)
    }

    private fun sha256(value: String): String =
        MessageDigest.getInstance("SHA-256")
            .digest(value.toByteArray(Charsets.UTF_8))
            .joinToString("") { byte -> "%02x".format(byte.toInt() and 0xff) }
}
