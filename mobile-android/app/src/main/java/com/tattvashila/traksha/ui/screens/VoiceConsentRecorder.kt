package com.tattvashila.traksha.ui.screens

import android.content.Context
import android.media.MediaRecorder
import android.os.Build
import android.util.Base64
import java.io.File
import java.util.UUID

internal class VoiceConsentRecorder(private val context: Context) {
    private var recorder: MediaRecorder? = null
    private var outputFile: File? = null

    fun start() {
        check(recorder == null) { "A consent recording is already active." }
        val file = File(context.cacheDir, "voice-consent-${UUID.randomUUID()}.m4a")
        val mediaRecorder = createRecorder(context)
        try {
            mediaRecorder.setAudioSource(MediaRecorder.AudioSource.MIC)
            mediaRecorder.setOutputFormat(MediaRecorder.OutputFormat.MPEG_4)
            mediaRecorder.setAudioEncoder(MediaRecorder.AudioEncoder.AAC)
            mediaRecorder.setAudioEncodingBitRate(64_000)
            mediaRecorder.setAudioSamplingRate(22_050)
            mediaRecorder.setOutputFile(file.absolutePath)
            mediaRecorder.prepare()
            mediaRecorder.start()
            outputFile = file
            recorder = mediaRecorder
        } catch (error: Exception) {
            mediaRecorder.release()
            file.delete()
            throw error
        }
    }

    fun stopAndReadBase64(): String {
        val activeRecorder = checkNotNull(recorder) { "There is no active voice recording." }
        val file = checkNotNull(outputFile)
        var stopped = false
        try {
            activeRecorder.stop()
            stopped = true
        } finally {
            activeRecorder.release()
            recorder = null
            outputFile = null
            if (!stopped) file.delete()
        }
        return try {
            Base64.encodeToString(file.readBytes(), Base64.NO_WRAP)
        } finally {
            file.delete()
        }
    }

    fun cancel() {
        val activeRecorder = recorder
        recorder = null
        outputFile?.delete()
        outputFile = null
        if (activeRecorder != null) {
            runCatching { activeRecorder.stop() }
            activeRecorder.release()
        }
    }

    @Suppress("DEPRECATION")
    private fun createRecorder(context: Context): MediaRecorder {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            MediaRecorder(context)
        } else {
            MediaRecorder()
        }
    }
}
