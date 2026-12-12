package com.tattvashila.traksha.ui.screens

import android.Manifest
import android.content.pm.PackageManager
import android.util.Base64
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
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
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import com.tattvashila.traksha.BuildConfig
import com.tattvashila.traksha.data.api.VoicePrompt
import com.tattvashila.traksha.ui.TrakshaUiState
import com.tattvashila.traksha.ui.theme.Amber
import com.tattvashila.traksha.ui.theme.Charcoal
import com.tattvashila.traksha.ui.theme.Emerald
import com.tattvashila.traksha.ui.theme.Slate
import com.tattvashila.traksha.ui.theme.SlateElevated
import com.tattvashila.traksha.ui.theme.TextSecondary
import kotlinx.coroutines.launch

private const val CLIP_DURATION_SECONDS = 10

@Composable
fun VoiceStudioScreen(
    state: TrakshaUiState,
    onBack: () -> Unit,
    onLoadPrompts: () -> Unit,
    onSubmitClip: (String, String, String, Double) -> Unit,
    onDismissMessage: () -> Unit,
) {
    val context = LocalContext.current
    val coroutineScope = rememberCoroutineScope()
    val recorder = remember { PcmWavRecorder() }
    var selectedPromptId by rememberSaveable { mutableStateOf("") }
    var selectedAssignmentId by rememberSaveable { mutableStateOf("") }
    var assignmentMenuExpanded by remember { mutableStateOf(false) }
    var isRecording by remember { mutableStateOf(false) }
    var recordedAudioBase64 by remember { mutableStateOf<String?>(null) }
    var recordingNotice by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(Unit) {
        onLoadPrompts()
    }

    val selectedPrompt = state.voicePrompts.firstOrNull { it.promptId == selectedPromptId }
    val selectedReceipt = state.receipts.firstOrNull { it.assignmentId == selectedAssignmentId }
        ?: state.receipts.firstOrNull()
    val assignmentAlreadyUsed = selectedReceipt?.let { receipt ->
        state.voiceSubmissions.any { it.assignmentId == receipt.assignmentId }
    } ?: false

    val captureClip: () -> Unit = {
        if (!isRecording) {
            coroutineScope.launch {
                isRecording = true
                recordingNotice = null
                recordedAudioBase64 = null
                try {
                    val wav = recorder.record(CLIP_DURATION_SECONDS)
                    recordedAudioBase64 = Base64.encodeToString(wav, Base64.NO_WRAP)
                    recordingNotice = "10-second PCM recording ready to submit."
                } catch (error: Exception) {
                    recordingNotice = error.message ?: "Recording could not be completed."
                } finally {
                    isRecording = false
                }
            }
        }
    }
    val microphonePermissionLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { granted ->
        if (granted) captureClip()
        else recordingNotice = "Microphone permission was not granted; no recording was made."
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(Charcoal)
            .statusBarsPadding(),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column {
                Text("VOICE STUDIO", color = Emerald, style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.Bold)
                Text("Regional knowledge prompts", color = TextSecondary, style = MaterialTheme.typography.labelMedium)
            }
            TextButton(onClick = onBack) {
                Text("‹ Control", color = MaterialTheme.colorScheme.onBackground)
            }
        }

        LazyColumn(
            modifier = Modifier.weight(1f).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp),
        ) {
            item {
                StudioWalletCard(balancePaise = state.walletBalancePaise)
            }
            item {
                StudioInfoCard(
                    text = if (BuildConfig.DEBUG) {
                        "Development build: quality scores use local test values. Production submissions require a trusted server-side voice verifier."
                    } else {
                        "Voice quality scoring is unavailable in this release until a trusted server-side verifier is configured."
                    },
                )
            }
            item {
                Text(
                    "SIGNED IP ASSIGNMENT",
                    color = Emerald,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.Bold,
                )
                Spacer(Modifier.height(6.dp))
                Box {
                    OutlinedButton(
                        onClick = { assignmentMenuExpanded = true },
                        enabled = state.receipts.isNotEmpty(),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            selectedReceipt?.let { "Assignment ${it.assignmentId}" }
                                ?: "Sign an assignment before recording",
                        )
                    }
                    DropdownMenu(
                        expanded = assignmentMenuExpanded,
                        onDismissRequest = { assignmentMenuExpanded = false },
                    ) {
                        state.receipts.forEach { receipt ->
                            DropdownMenuItem(
                                text = { Text(receipt.assignmentId) },
                                onClick = {
                                    selectedAssignmentId = receipt.assignmentId
                                    assignmentMenuExpanded = false
                                },
                            )
                        }
                    }
                }
            }
            item {
                Text(
                    "CHOOSE A RECORDING PROMPT",
                    color = Amber,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.Bold,
                )
            }
            if (state.voicePromptsLoading && state.voicePrompts.isEmpty()) {
                item {
                    Box(Modifier.fillMaxWidth().padding(20.dp), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(color = Emerald)
                    }
                }
            } else if (state.voicePrompts.isEmpty()) {
                item {
                    StudioInfoCard(text = "No prompts are available right now. Check your connection and try again.")
                }
            } else {
                items(state.voicePrompts, key = VoicePrompt::promptId) { prompt ->
                    PromptCard(
                        prompt = prompt,
                        selected = prompt.promptId == selectedPromptId,
                        onSelect = { selectedPromptId = prompt.promptId },
                    )
                }
            }

            item {
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    colors = CardDefaults.cardColors(containerColor = SlateElevated),
                    shape = RoundedCornerShape(18.dp),
                ) {
                    Column(
                        modifier = Modifier.fillMaxWidth().padding(18.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Text("RECORD YOUR RESPONSE", color = Emerald, fontWeight = FontWeight.Bold)
                        Text(
                            "Record a 10-second mono PCM clip. Audio is sent only after you choose Submit.",
                            color = TextSecondary,
                            style = MaterialTheme.typography.bodySmall,
                        )
                        Button(
                            onClick = {
                                val permissionGranted = ContextCompat.checkSelfPermission(
                                    context,
                                    Manifest.permission.RECORD_AUDIO,
                                ) == PackageManager.PERMISSION_GRANTED
                                if (permissionGranted) captureClip()
                                else microphonePermissionLauncher.launch(Manifest.permission.RECORD_AUDIO)
                            },
                            enabled = !isRecording,
                            modifier = Modifier.fillMaxWidth(),
                            colors = ButtonDefaults.buttonColors(containerColor = Amber),
                        ) {
                            if (isRecording) {
                                CircularProgressIndicator(strokeWidth = 2.dp, color = Charcoal)
                                Text("  Recording 10 seconds…", color = Charcoal)
                            } else {
                                Text("Record 10-second clip", color = Charcoal, fontWeight = FontWeight.Bold)
                            }
                        }
                        recordingNotice?.let {
                            Text(it, color = TextSecondary, style = MaterialTheme.typography.bodySmall)
                        }
                        if (recordedAudioBase64 != null) {
                            Button(
                                onClick = {
                                    val receipt = selectedReceipt
                                    val prompt = selectedPrompt
                                    val audio = recordedAudioBase64
                                    if (receipt != null && prompt != null && audio != null) {
                                        onSubmitClip(
                                            receipt.assignmentId,
                                            prompt.promptId,
                                            audio,
                                            CLIP_DURATION_SECONDS.toDouble(),
                                        )
                                    }
                                },
                                enabled = !state.voiceSubmitting && !assignmentAlreadyUsed &&
                                    selectedReceipt != null && selectedPrompt != null,
                                modifier = Modifier.fillMaxWidth(),
                                colors = ButtonDefaults.buttonColors(containerColor = Emerald),
                            ) {
                                if (state.voiceSubmitting) {
                                    CircularProgressIndicator(strokeWidth = 2.dp, color = Charcoal)
                                    Text("  Submitting…", color = Charcoal)
                                } else {
                                    Text(
                                        if (assignmentAlreadyUsed) "Assignment already used"
                                        else "Submit clip",
                                        color = Charcoal,
                                        fontWeight = FontWeight.Bold,
                                    )
                                }
                            }
                        }
                    }
                }
            }
            state.message?.let { message ->
                item {
                    StudioInfoCard(text = message, onDismiss = onDismissMessage)
                }
            }
        }

        androidx.compose.material3.NavigationBar(
            modifier = Modifier.navigationBarsPadding(),
            containerColor = Slate,
        ) {
            androidx.compose.material3.NavigationBarItem(
                selected = false,
                onClick = onBack,
                icon = { Text("⌂") },
                label = { Text("Control") },
            )
            androidx.compose.material3.NavigationBarItem(
                selected = true,
                onClick = {},
                icon = { Text("♫") },
                label = { Text("Voice") },
            )
        }
    }
}

@Composable
private fun StudioWalletCard(balancePaise: Long) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = Slate),
        shape = RoundedCornerShape(14.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 13.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text("LIVE WALLET", color = TextSecondary, style = MaterialTheme.typography.labelLarge)
            Text(
                "₹${formatRupees(balancePaise)}",
                color = Emerald,
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.Bold,
            )
        }
    }
}

@Composable
private fun PromptCard(prompt: VoicePrompt, selected: Boolean, onSelect: () -> Unit) {
    Card(
        onClick = onSelect,
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = if (selected) Emerald.copy(alpha = 0.14f) else Slate),
        shape = RoundedCornerShape(16.dp),
    ) {
        Column(Modifier.padding(16.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    "${prompt.languageDialect}  •  ${prompt.domainCategory.replace('_', ' ')}",
                    color = if (selected) Emerald else TextSecondary,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.Bold,
                )
                Text("₹${prompt.payoutInr}", color = Amber, fontWeight = FontWeight.Bold)
            }
            Spacer(Modifier.height(8.dp))
            Text(prompt.promptText, color = MaterialTheme.colorScheme.onBackground)
        }
    }
}

private fun formatRupees(paise: Long): String = "%d.%02d".format(paise / 100, paise % 100)

@Composable
private fun StudioInfoCard(text: String, onDismiss: (() -> Unit)? = null) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = Slate),
        shape = RoundedCornerShape(14.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(14.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(text, modifier = Modifier.weight(1f), color = TextSecondary, style = MaterialTheme.typography.bodySmall)
            if (onDismiss != null) {
                TextButton(onClick = onDismiss) {
                    Text("Dismiss", color = Emerald)
                }
            }
        }
    }
}
