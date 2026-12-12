package com.tattvashila.traksha.ui.screens

import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import java.nio.ByteOrder
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

class PcmWavRecorder {
    suspend fun record(durationSeconds: Int = 10): ByteArray = withContext(Dispatchers.IO) {
        require(durationSeconds in 5..60)
        val minimumBuffer = AudioRecord.getMinBufferSize(
            SAMPLE_RATE,
            AudioFormat.CHANNEL_IN_MONO,
            AudioFormat.ENCODING_PCM_16BIT,
        )
        check(minimumBuffer > 0) { "The microphone is not available on this device." }
        val recorder = AudioRecord(
            MediaRecorder.AudioSource.MIC,
            SAMPLE_RATE,
            AudioFormat.CHANNEL_IN_MONO,
            AudioFormat.ENCODING_PCM_16BIT,
            maxOf(minimumBuffer, RECORD_BUFFER_BYTES),
        )
        check(recorder.state == AudioRecord.STATE_INITIALIZED) {
            recorder.release()
            "The microphone could not be initialized."
        }

        try {
            recorder.startRecording()
            val expectedBytes = durationSeconds * SAMPLE_RATE * BYTES_PER_SAMPLE
            val pcm = ByteArrayOutputStream(expectedBytes)
            val buffer = ByteArray(minOf(maxOf(minimumBuffer, RECORD_BUFFER_BYTES), expectedBytes))
            while (pcm.size() < expectedBytes) {
                val read = recorder.read(
                    buffer,
                    0,
                    minOf(buffer.size, expectedBytes - pcm.size()),
                    AudioRecord.READ_BLOCKING,
                )
                check(read > 0) { "Audio recording stopped before the clip was complete." }
                pcm.write(buffer, 0, read)
            }
            val data = pcm.toByteArray()
            wavHeader(data.size) + data
        } finally {
            if (recorder.recordingState == AudioRecord.RECORDSTATE_RECORDING) {
                recorder.stop()
            }
            recorder.release()
        }
    }

    private fun wavHeader(dataSize: Int): ByteArray =
        ByteBuffer.allocate(WAV_HEADER_BYTES)
            .order(ByteOrder.LITTLE_ENDIAN)
            .put("RIFF".toByteArray(Charsets.US_ASCII))
            .putInt(dataSize + WAV_HEADER_BYTES - 8)
            .put("WAVE".toByteArray(Charsets.US_ASCII))
            .put("fmt ".toByteArray(Charsets.US_ASCII))
            .putInt(16)
            .putShort(1)
            .putShort(1)
            .putInt(SAMPLE_RATE)
            .putInt(SAMPLE_RATE * BYTES_PER_SAMPLE)
            .putShort(BYTES_PER_SAMPLE.toShort())
            .putShort(16)
            .put("data".toByteArray(Charsets.US_ASCII))
            .putInt(dataSize)
            .array()

    private companion object {
        const val SAMPLE_RATE = 16_000
        const val BYTES_PER_SAMPLE = 2
        const val WAV_HEADER_BYTES = 44
        const val RECORD_BUFFER_BYTES = 4096
    }
}
