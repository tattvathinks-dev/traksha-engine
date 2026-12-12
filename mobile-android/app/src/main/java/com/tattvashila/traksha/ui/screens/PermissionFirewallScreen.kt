package com.tattvashila.traksha.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.navigationBarsPadding
import com.tattvashila.traksha.ui.theme.Amber
import com.tattvashila.traksha.ui.theme.Charcoal
import com.tattvashila.traksha.ui.theme.Emerald
import com.tattvashila.traksha.ui.theme.Slate
import com.tattvashila.traksha.ui.theme.TextSecondary

@Composable
fun PermissionFirewallScreen(onContinue: () -> Unit) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(Charcoal)
            .statusBarsPadding()
            .navigationBarsPadding()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 24.dp, vertical = 28.dp),
        verticalArrangement = Arrangement.SpaceBetween,
    ) {
        Column {
            Text(
                text = "TRAKSHA",
                color = Emerald,
                style = MaterialTheme.typography.labelLarge,
                fontWeight = FontWeight.Bold,
                letterSpacing = 3.sp,
            )
            Spacer(Modifier.height(36.dp))
            Text(
                text = "Your data stays yours.",
                color = MaterialTheme.colorScheme.onBackground,
                style = MaterialTheme.typography.headlineLarge,
                fontWeight = FontWeight.SemiBold,
            )
            Spacer(Modifier.height(12.dp))
            Text(
                text = "A permission firewall is active before you sign in.",
                color = TextSecondary,
                style = MaterialTheme.typography.bodyLarge,
            )
            Spacer(Modifier.height(28.dp))

            FirewallRow(
                title = "Contacts",
                detail = "Never requested. Never read.",
            )
            FirewallRow(
                title = "Gallery and personal files",
                detail = "No gallery or external-storage access.",
            )
            FirewallRow(
                title = "SMS and call logs",
                detail = "Never requested. OTP is entered by you.",
            )
            Spacer(Modifier.height(16.dp))
            Card(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(18.dp),
                colors = CardDefaults.cardColors(containerColor = Slate),
            ) {
                Column(Modifier.padding(18.dp)) {
                    Text(
                        text = "Only when you use a feature",
                        color = Amber,
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Spacer(Modifier.height(8.dp))
                    Text(
                        text = "Microphone for a consent recording, fine location for Geo-Proof, and camera only for a camera feature. Android asks at the point of use; this screen requests nothing.",
                        color = TextSecondary,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
            }
        }

        Column {
            Spacer(Modifier.height(30.dp))
            Button(
                onClick = onContinue,
                modifier = Modifier.fillMaxWidth().height(54.dp),
                shape = RoundedCornerShape(16.dp),
                colors = ButtonDefaults.buttonColors(containerColor = Emerald),
            ) {
                Text(
                    text = "Continue to secure sign-in",
                    color = Charcoal,
                    fontWeight = FontWeight.Bold,
                )
            }
        }
    }
}

@Composable
private fun FirewallRow(title: String, detail: String) {
    Card(
        modifier = Modifier.fillMaxWidth().padding(bottom = 10.dp),
        shape = RoundedCornerShape(16.dp),
        colors = CardDefaults.cardColors(containerColor = Slate),
    ) {
        Column(Modifier.padding(horizontal = 18.dp, vertical = 14.dp)) {
            Text(
                text = "BLOCKED  ·  $title",
                color = Emerald,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.Bold,
            )
            Spacer(Modifier.height(4.dp))
            Text(text = detail, color = TextSecondary, style = MaterialTheme.typography.bodyMedium)
        }
    }
}
