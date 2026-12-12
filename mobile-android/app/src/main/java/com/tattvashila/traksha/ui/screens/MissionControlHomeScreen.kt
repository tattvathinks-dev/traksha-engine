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
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import com.tattvashila.traksha.ui.TrakshaUiState
import com.tattvashila.traksha.ui.theme.Amber
import com.tattvashila.traksha.ui.theme.Charcoal
import com.tattvashila.traksha.ui.theme.Emerald
import com.tattvashila.traksha.ui.theme.Slate
import com.tattvashila.traksha.ui.theme.SlateElevated
import com.tattvashila.traksha.ui.theme.TextSecondary
import java.math.BigDecimal

private enum class PermissionFeature {
    GEO,
    VOICE,
}

@Composable
fun MissionControlHomeScreen(
    state: TrakshaUiState,
    onOpenArchive: () -> Unit,
    onOpenGeoRadar: () -> Unit,
    onOpenVoiceStudio: () -> Unit,
    onRefreshWallet: () -> Unit,
    onRequestPayout: (String, String) -> Unit,
    onSetGeoProofEnabled: (Boolean) -> Unit,
    onSetVoiceStudioEnabled: (Boolean) -> Unit,
    onSetNightComputeEnabled: (Boolean) -> Unit,
    onDismissMessage: () -> Unit,
) {
    val context = LocalContext.current
    var showPayoutDialog by remember { mutableStateOf(false) }
    var pendingFeature by remember { mutableStateOf<PermissionFeature?>(null) }
    var permissionNotice by remember { mutableStateOf<String?>(null) }
    val activeModes = buildList {
        if (state.geoProofEnabled) add("Geo-Proof")
        if (state.voiceStudioEnabled) add("Voice Studio")
        if (state.nightComputeEnabled) add("Night Compute")
    }

    val permissionLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { granted ->
        when (pendingFeature) {
            PermissionFeature.GEO -> onSetGeoProofEnabled(granted)
            PermissionFeature.VOICE -> onSetVoiceStudioEnabled(granted)
            null -> Unit
        }
        permissionNotice = if (granted) null else "Permission not granted; the capability remains off."
        pendingFeature = null
    }

    LaunchedEffect(Unit) {
        onRefreshWallet()
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(Charcoal)
            .statusBarsPadding(),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 14.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column {
                Text(
                    "TRAKSHA",
                    color = Emerald,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = 2.sp,
                )
                Text("Mission control", color = TextSecondary, style = MaterialTheme.typography.labelMedium)
            }
            TextButton(onClick = onOpenArchive) {
                Text("Archive  ›", color = MaterialTheme.colorScheme.onBackground)
            }
        }

        Card(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp),
            colors = CardDefaults.cardColors(containerColor = Slate),
            shape = RoundedCornerShape(18.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth().padding(16.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column {
                    Text("AVAILABLE BALANCE", color = TextSecondary, style = MaterialTheme.typography.labelSmall)
                    Spacer(Modifier.height(3.dp))
                    Text(
                        text = "₹${formatRupees(state.walletBalancePaise)}",
                        color = MaterialTheme.colorScheme.onBackground,
                        style = MaterialTheme.typography.headlineSmall,
                        fontWeight = FontWeight.Bold,
                    )
                }
                Button(
                    onClick = { showPayoutDialog = true },
                    enabled = !state.payoutLoading && !state.walletLoading,
                    shape = RoundedCornerShape(12.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = Amber),
                ) {
                    if (state.payoutLoading) {
                        CircularProgressIndicator(strokeWidth = 2.dp, color = Charcoal)
                    } else {
                        Text("Withdraw to UPI", color = Charcoal, fontWeight = FontWeight.Bold)
                    }
                }
            }
        }

        Card(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp),
            colors = CardDefaults.cardColors(containerColor = Emerald.copy(alpha = 0.13f)),
            shape = RoundedCornerShape(14.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 11.dp),
                horizontalArrangement = Arrangement.Center,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("◆", color = Emerald)
                Text(
                    "  Shield Active • 0 Personal Files Accessed",
                    color = Emerald,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }

        if (state.message != null) {
            MessageCard(
                message = state.message,
                onDismiss = onDismissMessage,
            )
        }
        permissionNotice?.let {
            MessageCard(message = it, onDismiss = { permissionNotice = null })
        }

        LazyColumn(
            modifier = Modifier.weight(1f).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(14.dp),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(
                start = 16.dp,
                end = 16.dp,
                top = 6.dp,
                bottom = 16.dp,
            ),
        ) {
            item {
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    colors = CardDefaults.cardColors(containerColor = SlateElevated),
                    shape = RoundedCornerShape(20.dp),
                ) {
                    Column(Modifier.padding(20.dp)) {
                        Text(
                            if (activeModes.isEmpty()) "YOUR NEXT MISSION" else "ACTIVE CAPABILITIES",
                            color = Amber,
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = FontWeight.Bold,
                            letterSpacing = 1.5.sp,
                        )
                        Spacer(Modifier.height(10.dp))
                        Text(
                            if (activeModes.isEmpty()) "Earn on your terms."
                            else activeModes.joinToString(" · ") + " ready.",
                            color = MaterialTheme.colorScheme.onBackground,
                            style = MaterialTheme.typography.headlineSmall,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Spacer(Modifier.height(6.dp))
                        Text(
                            if (activeModes.isEmpty()) {
                                "Choose a capability to activate. Each control is independent; permissions are requested only when you turn on a feature that needs them."
                            } else {
                                "Your selected modes are active independently. You can change any capability without affecting the others."
                            },
                            color = TextSecondary,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                    }
                }
            }
            item {
                Button(
                    onClick = onOpenGeoRadar,
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(14.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = Emerald),
                ) {
                    Text("Open Geo-Proof Radar  ›", color = Charcoal, fontWeight = FontWeight.Bold)
                }
            }
            item {
                Button(
                    onClick = onOpenVoiceStudio,
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(14.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = Amber),
                ) {
                    Text("Open Voice Studio  ›", color = Charcoal, fontWeight = FontWeight.Bold)
                }
            }
            item {
                Text(
                    "CAPABILITIES",
                    modifier = Modifier.padding(top = 2.dp, start = 2.dp),
                    color = TextSecondary,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = 1.3.sp,
                )
            }
            item {
                MasterToggleCard(
                    title = "Geo-Proof",
                    detail = "Location permission is requested only when this mission mode is enabled.",
                    enabled = state.geoProofEnabled,
                    accent = Emerald,
                    onToggle = { enabled ->
                        if (!enabled) {
                            onSetGeoProofEnabled(false)
                        } else {
                            val granted = ContextCompat.checkSelfPermission(
                                context,
                                Manifest.permission.ACCESS_FINE_LOCATION,
                            ) == PackageManager.PERMISSION_GRANTED
                            if (granted) {
                                onSetGeoProofEnabled(true)
                            } else {
                                pendingFeature = PermissionFeature.GEO
                                permissionLauncher.launch(Manifest.permission.ACCESS_FINE_LOCATION)
                            }
                        }
                    },
                )
            }
            item {
                MasterToggleCard(
                    title = "Voice Studio",
                    detail = "Microphone permission is requested only when you activate voice work.",
                    enabled = state.voiceStudioEnabled,
                    accent = Emerald,
                    onToggle = { enabled ->
                        if (!enabled) {
                            onSetVoiceStudioEnabled(false)
                        } else {
                            val granted = ContextCompat.checkSelfPermission(
                                context,
                                Manifest.permission.RECORD_AUDIO,
                            ) == PackageManager.PERMISSION_GRANTED
                            if (granted) {
                                onSetVoiceStudioEnabled(true)
                            } else {
                                pendingFeature = PermissionFeature.VOICE
                                permissionLauncher.launch(Manifest.permission.RECORD_AUDIO)
                            }
                        }
                    },
                )
            }
            item {
                MasterToggleCard(
                    title = if (state.nightComputeRunning) "Night Compute · running" else "Night Compute",
                    detail = "Runs an allow-listed verification job locally only while charging, battery ≥40%, and thermal status is safe.",
                    enabled = state.nightComputeEnabled,
                    accent = Amber,
                    onToggle = onSetNightComputeEnabled,
                )
            }
            item {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 2.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text("Wallet ledger", color = TextSecondary, style = MaterialTheme.typography.bodyMedium)
                    TextButton(onClick = onRefreshWallet, enabled = !state.walletLoading) {
                        Text(if (state.walletLoading) "Refreshing…" else "Refresh", color = Emerald)
                    }
                }
            }
        }

        NavigationBar(
            modifier = Modifier.navigationBarsPadding(),
            containerColor = Slate,
        ) {
            NavigationBarItem(
                selected = true,
                onClick = {},
                icon = { Text("⌂") },
                label = { Text("Control") },
            )
            NavigationBarItem(
                selected = false,
                onClick = onOpenArchive,
                icon = { Text("◫") },
                label = { Text("Archive") },
            )
        }
    }

    if (showPayoutDialog) {
        WithdrawalDialog(
            loading = state.payoutLoading,
            availableBalancePaise = state.walletBalancePaise,
            onDismiss = { if (!state.payoutLoading) showPayoutDialog = false },
            onSubmit = { amount, upiVpa ->
                onRequestPayout(amount, upiVpa)
                showPayoutDialog = false
            },
        )
    }
}

@Composable
private fun MasterToggleCard(
    title: String,
    detail: String,
    enabled: Boolean,
    accent: androidx.compose.ui.graphics.Color,
    onToggle: (Boolean) -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = Slate),
        shape = RoundedCornerShape(16.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 13.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f).padding(end = 14.dp)) {
                Text(
                    title,
                    color = MaterialTheme.colorScheme.onBackground,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                )
                Spacer(Modifier.height(4.dp))
                Text(detail, color = TextSecondary, style = MaterialTheme.typography.bodySmall)
            }
            Switch(
                checked = enabled,
                onCheckedChange = onToggle,
                colors = SwitchDefaults.colors(
                    checkedThumbColor = Charcoal,
                    checkedTrackColor = accent,
                ),
            )
        }
    }
}

@Composable
private fun WithdrawalDialog(
    loading: Boolean,
    availableBalancePaise: Long,
    onDismiss: () -> Unit,
    onSubmit: (amount: String, upiVpa: String) -> Unit,
) {
    var amount by rememberSaveable { mutableStateOf("") }
    var upiVpa by rememberSaveable { mutableStateOf("") }
    val parsedAmount = amount.toBigDecimalOrNull()
    val minimumAmount = BigDecimal("5.00")
    val availableAmount = BigDecimal.valueOf(availableBalancePaise, 2)
    val belowMinimum = parsedAmount != null && parsedAmount < minimumAmount
    val exceedsBalance = parsedAmount != null && parsedAmount > availableAmount
    val validPrecision = parsedAmount != null && parsedAmount.scale() <= 2
    val validUpiID = upiVpa.matches(UPI_ID_PATTERN)

    AlertDialog(
        onDismissRequest = onDismiss,
        title = {
            Text("Withdraw to UPI", fontWeight = FontWeight.SemiBold)
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(
                    "Available balance ₹${formatRupees(availableBalancePaise)}",
                    color = TextSecondary,
                    style = MaterialTheme.typography.bodyMedium,
                )
                Text(
                    "Minimum withdrawal ₹5.00.",
                    color = TextSecondary,
                    style = MaterialTheme.typography.bodySmall,
                )
                OutlinedTextField(
                    value = amount,
                    onValueChange = { amount = it.filter { char -> char.isDigit() || char == '.' }.take(12) },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text("Amount in ₹") },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                    singleLine = true,
                )
                if (belowMinimum) {
                    Text("Enter at least ₹5.00.", color = MaterialTheme.colorScheme.error)
                }
                if (exceedsBalance) {
                    Text("Amount exceeds your available balance.", color = MaterialTheme.colorScheme.error)
                }
                if (!validPrecision && parsedAmount != null) {
                    Text("Use no more than two decimal places.", color = MaterialTheme.colorScheme.error)
                }
                OutlinedTextField(
                    value = upiVpa,
                    onValueChange = { upiVpa = it.take(193) },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text("UPI ID") },
                    placeholder = { Text("name@bank") },
                    singleLine = true,
                )
            }
        },
        confirmButton = {
            Button(
                onClick = { onSubmit(amount, upiVpa) },
                enabled = !loading &&
                    parsedAmount != null &&
                    parsedAmount >= minimumAmount &&
                    !exceedsBalance &&
                    validPrecision &&
                    validUpiID,
                colors = ButtonDefaults.buttonColors(containerColor = Amber),
            ) {
                Text(if (loading) "Submitting…" else "Withdraw to UPI", color = Charcoal)
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss, enabled = !loading) {
                Text("Cancel", color = TextSecondary)
            }
        },
        containerColor = Slate,
        titleContentColor = MaterialTheme.colorScheme.onBackground,
        textContentColor = TextSecondary,
    )
}

private fun formatRupees(paise: Long): String = "%d.%02d".format(paise / 100, paise % 100)

private val UPI_ID_PATTERN = Regex("^[A-Za-z0-9._-]{2,128}@[A-Za-z0-9]{2,64}$")
