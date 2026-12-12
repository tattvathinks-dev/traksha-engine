package com.tattvashila.traksha.ui.screens

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.core.content.ContextCompat
import com.tattvashila.traksha.ui.TrakshaUiState
import com.tattvashila.traksha.ui.theme.Amber
import com.tattvashila.traksha.ui.theme.Charcoal
import com.tattvashila.traksha.ui.theme.Emerald
import com.tattvashila.traksha.ui.theme.Slate
import com.tattvashila.traksha.ui.theme.SlateElevated
import com.tattvashila.traksha.ui.theme.TextSecondary
import kotlinx.coroutines.delay

@Composable
fun OtpAndLegalOnboardingScreen(
    state: TrakshaUiState,
    onVerifyOtp: (String, String) -> Unit,
    onSignAssignment: (String, String) -> Unit,
    onDismissMessage: () -> Unit,
    onAssignmentSigned: () -> Unit,
) {
    val context = LocalContext.current
    val recorder = remember(context) { VoiceConsentRecorder(context) }
    var phone by remember { mutableStateOf("") }
    var otp by remember { mutableStateOf("") }
    var commercialItemUuid by remember { mutableStateOf("") }
    var agreementAccepted by remember { mutableStateOf(false) }
    var consentVoiceprintBase64 by remember { mutableStateOf<String?>(null) }
    var recording by remember { mutableStateOf(false) }
    var secondsRemaining by remember { mutableIntStateOf(10) }
    var recordingError by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(state.receipts.lastOrNull()?.assignmentId) {
        if (state.receipts.isNotEmpty()) onAssignmentSigned()
    }
    DisposableEffect(recorder) {
        onDispose { recorder.cancel() }
    }

    val microphonePermission = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { granted ->
        if (granted) {
            try {
                recorder.start()
                recordingError = null
                recording = true
            } catch (error: Exception) {
                recordingError = error.message ?: "Could not start microphone recording."
            }
        } else {
            recordingError = "Microphone permission is needed only for this consent recording."
        }
    }

    LaunchedEffect(recording) {
        if (!recording) return@LaunchedEffect
        try {
            for (seconds in 10 downTo 1) {
                secondsRemaining = seconds
                delay(1_000)
            }
            consentVoiceprintBase64 = recorder.stopAndReadBase64()
            secondsRemaining = 0
        } catch (error: Exception) {
            recorder.cancel()
            consentVoiceprintBase64 = null
            recordingError = error.message ?: "The voice recording could not be saved."
        } finally {
            recording = false
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(Charcoal)
            .statusBarsPadding()
            .navigationBarsPadding()
            .imePadding()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 20.dp, vertical = 20.dp),
    ) {
        Text(
            text = "SECURE ONBOARDING",
            color = Emerald,
            style = MaterialTheme.typography.labelLarge,
            fontWeight = FontWeight.Bold,
            letterSpacing = 2.sp,
        )
        Spacer(Modifier.height(8.dp))
        Text(
            text = if (state.otpVerified) "Your rights, clearly stated." else "Verify your phone.",
            color = MaterialTheme.colorScheme.onBackground,
            style = MaterialTheme.typography.headlineMedium,
            fontWeight = FontWeight.SemiBold,
        )
        Spacer(Modifier.height(18.dp))

        if (state.message != null) {
            MessageCard(state.message, onDismissMessage)
            Spacer(Modifier.height(12.dp))
        }

        if (!state.otpVerified) {
            Card(
                colors = CardDefaults.cardColors(containerColor = Slate),
                shape = RoundedCornerShape(18.dp),
            ) {
                Column(Modifier.padding(18.dp)) {
                    Text(
                        "OTP verification",
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Spacer(Modifier.height(8.dp))
                    Text(
                        "Your number is hashed by Traksha's identity service. SMS and call-log access are not requested.",
                        color = TextSecondary,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    Spacer(Modifier.height(16.dp))
                    OutlinedTextField(
                        value = phone,
                        onValueChange = { phone = it },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("Mobile number") },
                        placeholder = { Text("+919876543210") },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Phone),
                        singleLine = true,
                        colors = onboardingFieldColors(),
                    )
                    Spacer(Modifier.height(10.dp))
                    OutlinedTextField(
                        value = otp,
                        onValueChange = { value -> otp = value.filter(Char::isDigit).take(6) },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text("6-digit OTP") },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword),
                        singleLine = true,
                        colors = onboardingFieldColors(),
                    )
                    Spacer(Modifier.height(16.dp))
                    Button(
                        onClick = { onVerifyOtp(phone, otp) },
                        enabled = !state.verifyingOtp && phone.isNotBlank() && otp.length == 6,
                        modifier = Modifier.fillMaxWidth().height(52.dp),
                        shape = RoundedCornerShape(14.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = Emerald),
                    ) {
                        if (state.verifyingOtp) {
                            CircularProgressIndicator(color = Charcoal, strokeWidth = 2.dp)
                        } else {
                            Text("Verify and continue", color = Charcoal, fontWeight = FontWeight.Bold)
                        }
                    }
                    if (com.tattvashila.traksha.BuildConfig.DEBUG) {
                        Spacer(Modifier.height(8.dp))
                        Text(
                            "Local OTP: 123456 · Play Integrity token is mocked in debug builds",
                            color = Amber,
                            style = MaterialTheme.typography.labelMedium,
                        )
                    }
                }
            }
        } else {
            AgreementSummaryCard()
            Spacer(Modifier.height(14.dp))

            Card(
                colors = CardDefaults.cardColors(containerColor = Slate),
                shape = RoundedCornerShape(18.dp),
            ) {
                Column(Modifier.padding(18.dp)) {
                    Text(
                        "Consent voice-print",
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Spacer(Modifier.height(6.dp))
                    Text(
                        "Record 10 seconds of speech. You may say, “I consent to the TRAKSHA-IP-v1.0-IN assignment.” The recording stays in temporary app cache, is sent only when you sign, and the backend stores a placeholder URI rather than the audio.",
                        color = TextSecondary,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    Spacer(Modifier.height(14.dp))
                    Button(
                        onClick = {
                            val granted = ContextCompat.checkSelfPermission(
                                context,
                                Manifest.permission.RECORD_AUDIO,
                            ) == PackageManager.PERMISSION_GRANTED
                            if (granted) {
                                try {
                                    recorder.start()
                                    recordingError = null
                                    recording = true
                                } catch (error: Exception) {
                                    recordingError = error.message ?: "Could not start microphone recording."
                                }
                            } else {
                                microphonePermission.launch(Manifest.permission.RECORD_AUDIO)
                            }
                        },
                        enabled = !recording && !state.signingAssignment,
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(14.dp),
                        colors = ButtonDefaults.buttonColors(
                            containerColor = if (recording) Amber else SlateElevated,
                        ),
                    ) {
                        Text(
                            text = when {
                                recording -> "Recording… ${secondsRemaining}s"
                                consentVoiceprintBase64 != null -> "Record again"
                                else -> "Record 10-second voice-print"
                            },
                            color = MaterialTheme.colorScheme.onBackground,
                        )
                    }
                    if (consentVoiceprintBase64 != null && !recording) {
                        Spacer(Modifier.height(8.dp))
                        Text("Consent recording ready", color = Emerald, style = MaterialTheme.typography.labelLarge)
                    }
                    recordingError?.let {
                        Spacer(Modifier.height(8.dp))
                        Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
            Spacer(Modifier.height(14.dp))

            OutlinedTextField(
                value = commercialItemUuid,
                onValueChange = { commercialItemUuid = it.trim() },
                modifier = Modifier.fillMaxWidth(),
                label = { Text("Commercial item UUID") },
                supportingText = { Text("Use the UUID for the accepted work item.") },
                singleLine = true,
                colors = onboardingFieldColors(),
            )
            Spacer(Modifier.height(8.dp))
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Checkbox(
                    checked = agreementAccepted,
                    onCheckedChange = { agreementAccepted = it },
                )
                Text(
                    "I understand and accept the perpetual commercial assignment above.",
                    color = TextSecondary,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            Spacer(Modifier.height(10.dp))
            Button(
                onClick = {
                    consentVoiceprintBase64?.let { onSignAssignment(commercialItemUuid, it) }
                },
                enabled = agreementAccepted &&
                    consentVoiceprintBase64 != null &&
                    commercialItemUuid.isNotBlank() &&
                    !state.signingAssignment &&
                    !recording,
                modifier = Modifier.fillMaxWidth().height(54.dp),
                shape = RoundedCornerShape(16.dp),
                colors = ButtonDefaults.buttonColors(containerColor = Emerald),
            ) {
                if (state.signingAssignment) {
                    CircularProgressIndicator(color = Charcoal, strokeWidth = 2.dp)
                } else {
                    Text("Accept & Assign Rights", color = Charcoal, fontWeight = FontWeight.Bold)
                }
            }
            Spacer(Modifier.height(12.dp))
            Text(
                "Agreement: TRAKSHA-IP-v1.0-IN",
                color = TextSecondary,
                style = MaterialTheme.typography.labelSmall,
            )
        }
    }
}

@Composable
private fun AgreementSummaryCard() {
    Card(
        colors = CardDefaults.cardColors(containerColor = Slate),
        shape = RoundedCornerShape(18.dp),
    ) {
        Column(Modifier.padding(18.dp)) {
            Text(
                "Perpetual Commercial IP Assignment",
                color = Amber,
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
            )
            Spacer(Modifier.height(4.dp))
            Text("TRAKSHA-IP-v1.0-IN · Tattvashila Labs", color = TextSecondary)
            Spacer(Modifier.height(12.dp))
            AgreementPoint(
                "You irrevocably and exclusively assign all copyright, performer's rights, and neighbouring rights in submitted audio and ground-truth media to Tattvashila Labs, worldwide and in perpetuity (Section 19).",
            )
            AgreementPoint(
                "The company may sublicense, distribute, transcribe, and include the assigned works in AI-training datasets and enterprise APIs.",
            )
            AgreementPoint(
                "After quality approval, the one-time task payout is full and final consideration; there are no recurring royalties.",
            )
            AgreementPoint(
                "Your name, phone, UPI, and other direct personal information are removed before commercial release. Licensees may not clone your voice to impersonate you or create deepfakes.",
            )
            AgreementPoint(
                "Electronic execution uses OTP verification, device attestation, and your recorded consent voice-print (Section 10A).",
            )
            Spacer(Modifier.height(8.dp))
            Text(
                "This is an assignment of rights, not a recurring licence. Review the complete agreement before accepting.",
                color = TextSecondary,
                style = MaterialTheme.typography.bodySmall,
            )
        }
    }
}

@Composable
private fun AgreementPoint(text: String) {
    Row(
        modifier = Modifier.padding(vertical = 5.dp),
        horizontalArrangement = Arrangement.spacedBy(9.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Text("•", color = Emerald, fontWeight = FontWeight.Bold)
        Text(text, color = MaterialTheme.colorScheme.onBackground, style = MaterialTheme.typography.bodyMedium)
    }
}

@Composable
internal fun MessageCard(message: String, onDismiss: () -> Unit) {
    Card(
        colors = CardDefaults.cardColors(containerColor = SlateElevated),
        shape = RoundedCornerShape(14.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(start = 14.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = message,
                modifier = Modifier.weight(1f).padding(vertical = 8.dp),
                color = MaterialTheme.colorScheme.error,
                style = MaterialTheme.typography.bodyMedium,
            )
            TextButton(onClick = onDismiss) {
                Text("Dismiss", color = TextSecondary)
            }
        }
    }
}

@Composable
private fun onboardingFieldColors() = OutlinedTextFieldDefaults.colors(
    focusedBorderColor = Emerald,
    unfocusedBorderColor = TextSecondary,
    focusedLabelColor = Emerald,
    cursorColor = Emerald,
)
