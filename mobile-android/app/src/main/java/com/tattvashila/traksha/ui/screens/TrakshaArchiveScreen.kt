package com.tattvashila.traksha.ui.screens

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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.foundation.layout.statusBarsPadding
import com.tattvashila.traksha.data.api.GeoProofAudit
import com.tattvashila.traksha.data.api.LegalReceipt
import com.tattvashila.traksha.data.api.VoiceSubmissionAudit
import com.tattvashila.traksha.ui.WasmExecutionLog
import com.tattvashila.traksha.ui.theme.Charcoal
import com.tattvashila.traksha.ui.theme.Emerald
import com.tattvashila.traksha.ui.theme.Slate
import com.tattvashila.traksha.ui.theme.SlateElevated
import com.tattvashila.traksha.ui.theme.TextSecondary

@Composable
fun TrakshaArchiveScreen(
    receipts: List<LegalReceipt>,
    voiceSubmissions: List<VoiceSubmissionAudit>,
    geoProofs: List<GeoProofAudit>,
    wasmLogs: List<WasmExecutionLog>,
    loading: Boolean,
    error: String?,
    onRefresh: () -> Unit,
    onDismissError: () -> Unit,
    onBack: () -> Unit,
) {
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
                Text("TRAKSHA ARCHIVE", color = Emerald, style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.Bold)
                Text("Immutable audit feed", color = TextSecondary, style = MaterialTheme.typography.labelMedium)
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                TextButton(onClick = onRefresh, enabled = !loading) {
                    if (loading) {
                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = Emerald)
                    } else {
                        Text("Refresh", color = Emerald)
                    }
                }
                TextButton(onClick = onBack) {
                    Text("‹ Control", color = MaterialTheme.colorScheme.onBackground)
                }
            }
        }

        LazyColumn(
            modifier = Modifier.weight(1f).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(14.dp),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp),
        ) {
            if (error != null) {
                item {
                    EmptyAuditCard(title = "Archive update failed", detail = error)
                    TextButton(onClick = onDismissError) {
                        Text("Dismiss", color = Emerald)
                    }
                }
            }
            item {
                SectionTitle(title = "CONTRACT RECEIPTS", subtitle = "Server-issued SHA-256 proofs")
            }
            item {
                if (receipts.isEmpty()) {
                    EmptyAuditCard(
                        title = "No contract receipts yet",
                        detail = "A receipt appears here after an assignment is signed and acknowledged by the backend.",
                    )
                }
            }
            if (receipts.isNotEmpty()) {
                items(receipts, key = LegalReceipt::assignmentId) { receipt ->
                    ReceiptCard(receipt)
                }
            }
            item {
                Spacer(Modifier.height(4.dp))
                SectionTitle(
                    title = "VOICE SUBMISSION AUDITS",
                    subtitle = "Anonymized Vault B clip IDs linked to Vault A receipts",
                )
            }
            if (voiceSubmissions.isEmpty()) {
                item {
                    EmptyAuditCard(
                        title = "No voice submissions yet",
                        detail = "Accepted clips and one-time wallet credits appear here after the server records them.",
                    )
                }
            } else {
                items(voiceSubmissions, key = VoiceSubmissionAudit::clipUuid) { audit ->
                    VoiceAuditCard(audit)
                }
            }
            item {
                Spacer(Modifier.height(4.dp))
                SectionTitle(
                    title = "GEO-PROOF AUDITS",
                    subtitle = "Anonymized Vault B proofs linked to Vault A receipts",
                )
            }
            if (geoProofs.isEmpty()) {
                item {
                    EmptyAuditCard(
                        title = "No geo proofs yet",
                        detail = "Accepted location proofs and wallet credits appear here after the server records them.",
                    )
                }
            } else {
                items(geoProofs, key = GeoProofAudit::proofUuid) { audit ->
                    GeoProofAuditCard(audit)
                }
            }
            item {
                Spacer(Modifier.height(4.dp))
                SectionTitle(
                    title = "WASM SANDBOX EXECUTIONS",
                    subtitle = "Verified execution records",
                )
            }
            if (wasmLogs.isEmpty()) {
                item {
                    EmptyAuditCard(
                        title = "No execution logs available",
                        detail = "No sandbox execution records are available for this account yet. No records are fabricated on this device.",
                    )
                }
            } else {
                items(wasmLogs, key = WasmExecutionLog::id) { log ->
                    WasmLogCard(log)
                }
            }
            item {
                Text(
                    "This feed is read-only. Legal receipt hashes are issued by the server.",
                    modifier = Modifier.padding(top = 4.dp),
                    color = TextSecondary,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
        }

        NavigationBar(
            modifier = Modifier.navigationBarsPadding(),
            containerColor = Slate,
        ) {
            NavigationBarItem(
                selected = false,
                onClick = onBack,
                icon = { Text("⌂") },
                label = { Text("Control") },
            )
            NavigationBarItem(
                selected = true,
                onClick = {},
                icon = { Text("◫") },
                label = { Text("Archive") },
            )
        }
    }
}

@Composable
private fun VoiceAuditCard(audit: VoiceSubmissionAudit) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = Slate),
        shape = RoundedCornerShape(18.dp),
    ) {
        Column(Modifier.padding(18.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("VOICE CLIP ACCEPTED", color = Emerald, fontWeight = FontWeight.Bold)
                Text("₹${audit.payoutInr}", color = Emerald, fontWeight = FontWeight.SemiBold)
            }
            Spacer(Modifier.height(10.dp))
            AuditField("Clip UUID", audit.clipUuid)
            AuditField("Assignment", audit.assignmentId)
            AuditField("Submitted at", audit.submittedAt)
            HorizontalDivider(
                modifier = Modifier.padding(vertical = 12.dp),
                color = SlateElevated,
            )
            Text("VOICE AUDIT · SHA-256", color = TextSecondary, style = MaterialTheme.typography.labelSmall)
            Spacer(Modifier.height(6.dp))
            SelectionContainer {
                Text(
                    audit.auditSha256,
                    color = Emerald,
                    style = MaterialTheme.typography.bodySmall,
                    fontWeight = FontWeight.Medium,
                )
            }
            Spacer(Modifier.height(8.dp))
            Text("AUDIO · SHA-256", color = TextSecondary, style = MaterialTheme.typography.labelSmall)
            Spacer(Modifier.height(6.dp))
            SelectionContainer {
                Text(audit.audioSha256, color = TextSecondary, style = MaterialTheme.typography.bodySmall)
            }
        }
    }
}

@Composable
private fun GeoProofAuditCard(audit: GeoProofAudit) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = Slate),
        shape = RoundedCornerShape(18.dp),
    ) {
        Column(Modifier.padding(18.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("GEO PROOF ACCEPTED", color = Emerald, fontWeight = FontWeight.Bold)
                Text("₹${audit.payoutInr}", color = Emerald, fontWeight = FontWeight.SemiBold)
            }
            Spacer(Modifier.height(10.dp))
            AuditField("Proof UUID", audit.proofUuid)
            AuditField("Mission", audit.missionId)
            AuditField("Assignment", audit.assignmentId)
            AuditField("Submitted at", audit.submittedAt)
            HorizontalDivider(Modifier.padding(vertical = 12.dp), color = SlateElevated)
            Text("PROOF · SHA-256", color = TextSecondary, style = MaterialTheme.typography.labelSmall)
            Spacer(Modifier.height(6.dp))
            SelectionContainer {
                Text(audit.proofSha256, color = Emerald, style = MaterialTheme.typography.bodySmall)
            }
            Spacer(Modifier.height(8.dp))
            Text("IMAGE · SHA-256", color = TextSecondary, style = MaterialTheme.typography.labelSmall)
            Spacer(Modifier.height(6.dp))
            SelectionContainer {
                Text(audit.imageSha256, color = TextSecondary, style = MaterialTheme.typography.bodySmall)
            }
        }
    }
}

@Composable
private fun SectionTitle(title: String, subtitle: String) {
    Column {
        Text(title, color = Emerald, style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.Bold)
        Text(subtitle, color = TextSecondary, style = MaterialTheme.typography.bodySmall)
    }
}

@Composable
private fun ReceiptCard(receipt: LegalReceipt) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = Slate),
        shape = RoundedCornerShape(18.dp),
    ) {
        Column(Modifier.padding(18.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("ASSIGNMENT SIGNED", color = Emerald, fontWeight = FontWeight.Bold)
                Text(receipt.agreementVersion, color = TextSecondary, style = MaterialTheme.typography.labelSmall)
            }
            Spacer(Modifier.height(12.dp))
            AuditField("Receipt ID", receipt.assignmentId)
            AuditField("Commercial item", receipt.commercialItemUuid)
            AuditField("Signed at", receipt.createdAt)
            HorizontalDivider(
                modifier = Modifier.padding(vertical = 12.dp),
                color = SlateElevated,
            )
            Text("SIGNED CONTRACT · SHA-256", color = TextSecondary, style = MaterialTheme.typography.labelSmall)
            Spacer(Modifier.height(6.dp))
            SelectionContainer {
                Text(
                    receipt.signedContractSha256,
                    color = Emerald,
                    style = MaterialTheme.typography.bodySmall,
                    fontWeight = FontWeight.Medium,
                )
            }
        }
    }
}

@Composable
private fun AuditField(label: String, value: String) {
    Column(Modifier.padding(vertical = 4.dp)) {
        Text(label, color = TextSecondary, style = MaterialTheme.typography.labelSmall)
        Text(value, color = MaterialTheme.colorScheme.onBackground, style = MaterialTheme.typography.bodySmall)
    }
}

@Composable
private fun EmptyAuditCard(title: String, detail: String) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = Slate),
        shape = RoundedCornerShape(18.dp),
    ) {
        Column(Modifier.padding(18.dp)) {
            Text(title, color = MaterialTheme.colorScheme.onBackground, fontWeight = FontWeight.SemiBold)
            Spacer(Modifier.height(5.dp))
            Text(detail, color = TextSecondary, style = MaterialTheme.typography.bodySmall)
        }
    }
}

@Composable
private fun WasmLogCard(log: WasmExecutionLog) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = Slate),
        shape = RoundedCornerShape(16.dp),
    ) {
        Column(Modifier.padding(16.dp)) {
            Text(log.status, color = Emerald, fontWeight = FontWeight.Bold)
            Spacer(Modifier.height(6.dp))
            AuditField("Task", log.taskId)
            log.proofUuid.takeIf { it.isNotBlank() }?.let { AuditField("Proof UUID", it) }
            log.assignmentId.takeIf { it.isNotBlank() }?.let { AuditField("Assignment", it) }
            AuditField("Wasm SHA-256", log.wasmSha256)
            log.outputSha256.takeIf { it.isNotBlank() }?.let {
                Text("OUTPUT · SHA-256", color = TextSecondary, style = MaterialTheme.typography.labelSmall)
                Spacer(Modifier.height(6.dp))
                SelectionContainer {
                    Text(it, color = Emerald, style = MaterialTheme.typography.bodySmall)
                }
            }
            log.payoutInr.takeIf { it.isNotBlank() }?.let {
                AuditField("One-time payout", "₹$it")
            }
            AuditField("Executed", log.createdAt)
        }
    }
}
