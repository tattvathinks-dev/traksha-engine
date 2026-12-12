package com.tattvashila.traksha.ui.screens

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.location.Location
import android.location.LocationListener
import android.location.LocationManager
import android.os.Bundle
import android.os.Looper
import android.os.SystemClock
import android.hardware.Sensor
import android.hardware.SensorEvent
import android.hardware.SensorEventListener
import android.hardware.SensorManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import com.tattvashila.traksha.data.api.GeoMission
import com.tattvashila.traksha.ui.TrakshaUiState
import com.tattvashila.traksha.ui.theme.Amber
import com.tattvashila.traksha.ui.theme.Charcoal
import com.tattvashila.traksha.ui.theme.Emerald
import com.tattvashila.traksha.ui.theme.Slate
import com.tattvashila.traksha.ui.theme.SlateElevated
import com.tattvashila.traksha.ui.theme.TextSecondary
import java.io.ByteArrayOutputStream
import java.security.MessageDigest
import kotlin.math.sqrt

private data class GeoFix(
    val latitude: Double,
    val longitude: Double,
    val accuracyMeters: Float,
    val observedAtElapsedRealtime: Long,
)

private data class SensorSample(
    val norm: Double,
    val observedAtNanos: Long,
)

@Composable
fun GeoProofRadarScreen(
    state: TrakshaUiState,
    onBack: () -> Unit,
    onLoadNearbyMissions: (Double, Double) -> Unit,
    onSubmitProof: (String, String, Double, Double, Double, Double, String, Boolean) -> Unit,
    onDismissMessage: () -> Unit,
) {
    val context = LocalContext.current
    val locationPermissionGranted = remember {
        mutableStateOf(
            ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) ==
                PackageManager.PERMISSION_GRANTED,
        )
    }
    val cameraPermissionGranted = remember {
        mutableStateOf(
            ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) ==
                PackageManager.PERMISSION_GRANTED,
        )
    }
    var locationFix by remember { mutableStateOf<GeoFix?>(null) }
    var locationNotice by remember { mutableStateOf<String?>(null) }
    var sensorNotice by remember { mutableStateOf<String?>(null) }
    var accelSample by remember { mutableStateOf<SensorSample?>(null) }
    var gyroSample by remember { mutableStateOf<SensorSample?>(null) }
    var selectedMissionId by rememberSaveable { mutableStateOf("") }
    var selectedAssignmentId by rememberSaveable { mutableStateOf("") }
    var assignmentMenuExpanded by remember { mutableStateOf(false) }
    var imageHash by remember { mutableStateOf<String?>(null) }
    var capturedBitmap by remember { mutableStateOf<Bitmap?>(null) }
    var piiBlurredAttested by remember { mutableStateOf(false) }
    var cameraNotice by remember { mutableStateOf<String?>(null) }
    var lastQueriedFix by remember { mutableStateOf<GeoFix?>(null) }

    val locationPermissionLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { granted ->
        locationPermissionGranted.value = granted
        locationNotice = if (granted) null else "Location permission is required for GPS mission checks."
    }
    val cameraPermissionLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { granted ->
        cameraPermissionGranted.value = granted
        if (granted) cameraNotice = null
        else cameraNotice = "Camera permission is required to capture a proof image."
    }
    val cameraLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.TakePicturePreview(),
    ) { bitmap ->
        if (bitmap == null) {
            cameraNotice = "No image was captured."
            return@rememberLauncherForActivityResult
        }
        try {
            val bytes = ByteArrayOutputStream().use { output ->
                check(bitmap.compress(Bitmap.CompressFormat.JPEG, 90, output)) {
                    "Could not encode the captured image."
                }
                output.toByteArray()
            }
            imageHash = MessageDigest.getInstance("SHA-256")
                .digest(bytes)
                .joinToString("") { byte -> "%02x".format(byte.toInt() and 0xff) }
            capturedBitmap = bitmap
            piiBlurredAttested = false
            cameraNotice = "Image fingerprint ready. Review it and confirm no personal details remain visible."
        } catch (error: Exception) {
            bitmap.recycle()
            cameraNotice = error.message ?: "Could not fingerprint the captured image."
        }
    }

    DisposableEffect(locationPermissionGranted.value) {
        if (!locationPermissionGranted.value) {
            onDispose { }
        } else {
            val locationManager = context.getSystemService(Context.LOCATION_SERVICE) as LocationManager
            val listener = object : LocationListener {
                override fun onLocationChanged(location: Location) {
                    locationFix = GeoFix(
                        latitude = location.latitude,
                        longitude = location.longitude,
                        accuracyMeters = location.accuracy,
                        observedAtElapsedRealtime = SystemClock.elapsedRealtime(),
                    )
                    locationNotice = null
                }

                @Deprecated("Deprecated in Android")
                override fun onStatusChanged(provider: String?, status: Int, extras: Bundle?) = Unit

                override fun onProviderEnabled(provider: String) {
                    locationNotice = null
                }

                override fun onProviderDisabled(provider: String) {
                    locationNotice = "Enable GPS to receive a live location fix."
                }
            }
            try {
                if (!locationManager.isProviderEnabled(LocationManager.GPS_PROVIDER)) {
                    locationNotice = "Enable GPS to receive a live location fix."
                } else {
                    locationManager.requestLocationUpdates(
                        LocationManager.GPS_PROVIDER,
                        1_000L,
                        0f,
                        listener,
                        Looper.getMainLooper(),
                    )
                }
            } catch (error: SecurityException) {
                locationNotice = "Location permission was revoked; allow it to use the radar."
            } catch (error: IllegalArgumentException) {
                locationNotice = "GPS location is unavailable on this device."
            }
            onDispose {
                locationManager.removeUpdates(listener)
            }
        }
    }

    val sensorManager = remember {
        context.getSystemService(Context.SENSOR_SERVICE) as SensorManager
    }
    DisposableEffect(sensorManager) {
        val accelerometer = sensorManager.getDefaultSensor(Sensor.TYPE_ACCELEROMETER)
        val gyroscope = sensorManager.getDefaultSensor(Sensor.TYPE_GYROSCOPE)
        val listener = object : SensorEventListener {
            override fun onSensorChanged(event: SensorEvent) {
                val norm = sqrt(
                    event.values.fold(0.0) { total, value ->
                        total + value.toDouble() * value.toDouble()
                    },
                )
                val sample = SensorSample(norm, event.timestamp)
                when (event.sensor.type) {
                    Sensor.TYPE_ACCELEROMETER -> accelSample = sample
                    Sensor.TYPE_GYROSCOPE -> gyroSample = sample
                }
            }

            override fun onAccuracyChanged(sensor: Sensor?, accuracy: Int) = Unit
        }
        val hasAccel = accelerometer != null &&
            sensorManager.registerListener(listener, accelerometer, SensorManager.SENSOR_DELAY_GAME)
        val hasGyro = gyroscope != null &&
            sensorManager.registerListener(listener, gyroscope, SensorManager.SENSOR_DELAY_GAME)
        if (!hasAccel || !hasGyro) {
            sensorNotice = "This device needs both accelerometer and gyroscope sensors for proof."
        }
        onDispose {
            sensorManager.unregisterListener(listener)
        }
    }

    LaunchedEffect(locationFix?.latitude, locationFix?.longitude) {
        val fix = locationFix ?: return@LaunchedEffect
        val previous = lastQueriedFix
        val movedMeters = if (previous == null) {
            Double.POSITIVE_INFINITY
        } else {
            val results = FloatArray(1)
            Location.distanceBetween(
                previous.latitude,
                previous.longitude,
                fix.latitude,
                fix.longitude,
                results,
            )
            results[0].toDouble()
        }
        if (movedMeters >= 30) {
            lastQueriedFix = fix
            onLoadNearbyMissions(fix.latitude, fix.longitude)
        }
    }

    val selectedMission = state.geoMissions.firstOrNull { it.missionId == selectedMissionId }
        ?: state.geoMissions.firstOrNull()
    val selectedReceipt = state.receipts.firstOrNull { it.assignmentId == selectedAssignmentId }
        ?: state.receipts.firstOrNull()
    val assignmentAlreadyUsed = selectedReceipt?.let { receipt ->
        state.geoProofAudits.any { it.assignmentId == receipt.assignmentId }
    } ?: false
    val missionAlreadySubmitted = selectedMission?.let { mission ->
        state.geoProofAudits.any { it.missionId == mission.missionId }
    } ?: false
    val nowNanos = SystemClock.elapsedRealtimeNanos()
    val accelIsFresh = accelSample != null && nowNanos - accelSample!!.observedAtNanos < 5_000_000_000L
    val gyroIsFresh = gyroSample != null && nowNanos - gyroSample!!.observedAtNanos < 5_000_000_000L
    val fixIsFresh = locationFix != null &&
        SystemClock.elapsedRealtime() - locationFix!!.observedAtElapsedRealtime < 30_000L &&
        locationFix!!.accuracyMeters <= 50f

    Column(
        modifier = Modifier.fillMaxSize().background(Charcoal),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column {
                Text("GEO-PROOF RADAR", color = Emerald, style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.Bold)
                Text("GPS · IMU · image fingerprint", color = TextSecondary, style = MaterialTheme.typography.labelMedium)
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
                RadarStatusCard(
                    locationFix = locationFix,
                    fixIsFresh = fixIsFresh,
                    accelSample = accelSample,
                    accelIsFresh = accelIsFresh,
                    gyroSample = gyroSample,
                    gyroIsFresh = gyroIsFresh,
                    notices = listOfNotNull(locationNotice, sensorNotice),
                    onRequestLocation = {
                        locationPermissionLauncher.launch(Manifest.permission.ACCESS_FINE_LOCATION)
                    },
                )
            }
            item {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text("NEARBY MISSIONS", color = Emerald, fontWeight = FontWeight.Bold)
                    TextButton(
                        onClick = {
                            locationFix?.let { onLoadNearbyMissions(it.latitude, it.longitude) }
                        },
                        enabled = locationFix != null && !state.geoMissionsLoading,
                    ) {
                        Text(if (state.geoMissionsLoading) "Scanning…" else "Refresh", color = Emerald)
                    }
                }
            }
            if (state.geoMissionsLoading && state.geoMissions.isEmpty()) {
                item {
                    Box(Modifier.fillMaxWidth().padding(20.dp), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(color = Emerald)
                    }
                }
            } else if (state.geoMissions.isEmpty()) {
                item {
                    RadarInfoCard(
                        text = "No missions are available within their geofence. Move closer to a mission and refresh the radar.",
                    )
                }
            } else {
                items(state.geoMissions, key = GeoMission::missionId) { mission ->
                    GeoMissionCard(
                        mission = mission,
                        selected = selectedMission?.missionId == mission.missionId,
                        alreadySubmitted = state.geoProofAudits.any { it.missionId == mission.missionId },
                        onSelect = { selectedMissionId = mission.missionId },
                    )
                }
            }
            item {
                Text("SIGNED IP ASSIGNMENT", color = Amber, fontWeight = FontWeight.Bold)
                Spacer(Modifier.height(4.dp))
                Box {
                    OutlinedButton(
                        onClick = { assignmentMenuExpanded = true },
                        enabled = state.receipts.isNotEmpty(),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(selectedReceipt?.let { "Assignment ${it.assignmentId}" } ?: "Sign an assignment first")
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
                Card(
                    modifier = Modifier.fillMaxWidth(),
                    colors = CardDefaults.cardColors(containerColor = SlateElevated),
                    shape = RoundedCornerShape(18.dp),
                ) {
                    Column(
                        modifier = Modifier.fillMaxWidth().padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Text("CRYPTOGRAPHIC CAMERA PROOF", color = Emerald, fontWeight = FontWeight.Bold)
                        Text(
                            "Capture the storefront or road without people, faces, or license plates. The image stays on this device; only its SHA-256 fingerprint is submitted.",
                            color = TextSecondary,
                            style = MaterialTheme.typography.bodySmall,
                        )
                        Button(
                            onClick = {
                                imageHash = null
                                capturedBitmap = null
                                piiBlurredAttested = false
                                if (cameraPermissionGranted.value) cameraLauncher.launch(null)
                                else cameraPermissionLauncher.launch(Manifest.permission.CAMERA)
                            },
                            modifier = Modifier.fillMaxWidth(),
                            colors = ButtonDefaults.buttonColors(containerColor = Amber),
                        ) {
                            Text("Capture proof image", color = Charcoal, fontWeight = FontWeight.Bold)
                        }
                        capturedBitmap?.let { bitmap ->
                            Image(
                                bitmap = bitmap.asImageBitmap(),
                                contentDescription = "Captured geo proof preview",
                                modifier = Modifier.fillMaxWidth().height(180.dp),
                                contentScale = ContentScale.Crop,
                            )
                        }
                        imageHash?.let { hash ->
                            Text("IMAGE SHA-256", color = TextSecondary, style = MaterialTheme.typography.labelSmall)
                            Text(hash, color = Emerald, style = MaterialTheme.typography.bodySmall)
                        }
                        cameraNotice?.let {
                            Text(it, color = TextSecondary, style = MaterialTheme.typography.bodySmall)
                        }
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Checkbox(
                                checked = piiBlurredAttested,
                                onCheckedChange = { piiBlurredAttested = it },
                                enabled = imageHash != null,
                            )
                            Text(
                                "I verified that personal information is absent or blurred.",
                                color = TextSecondary,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                    }
                }
            }
            item {
                Button(
                    onClick = {
                        val fix = locationFix
                        val accel = accelSample
                        val gyro = gyroSample
                        val receipt = selectedReceipt
                        val mission = selectedMission
                        val hash = imageHash
                        if (fix != null && accel != null && gyro != null && receipt != null &&
                            mission != null && hash != null
                        ) {
                            onSubmitProof(
                                receipt.assignmentId,
                                mission.missionId,
                                fix.latitude,
                                fix.longitude,
                                accel.norm,
                                gyro.norm,
                                hash,
                                piiBlurredAttested,
                            )
                        }
                    },
                    enabled = !state.geoSubmitting && !assignmentAlreadyUsed && !missionAlreadySubmitted &&
                        selectedMission != null && selectedReceipt != null &&
                        fixIsFresh && accelIsFresh && gyroIsFresh &&
                        imageHash != null && piiBlurredAttested,
                    modifier = Modifier.fillMaxWidth(),
                    colors = ButtonDefaults.buttonColors(containerColor = Emerald),
                ) {
                    if (state.geoSubmitting) {
                        CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp, color = Charcoal)
                        Text("  Submitting proof…", color = Charcoal)
                    } else {
                        Text(
                            if (assignmentAlreadyUsed) "Assignment already used"
                            else if (missionAlreadySubmitted) "Mission already completed"
                            else "Submit geo proof",
                            color = Charcoal,
                            fontWeight = FontWeight.Bold,
                        )
                    }
                }
            }
            state.message?.let { message ->
                item {
                    RadarInfoCard(text = message, onDismiss = onDismissMessage)
                }
            }
        }

        NavigationBar(modifier = Modifier.navigationBarsPadding(), containerColor = Slate) {
            NavigationBarItem(
                selected = false,
                onClick = onBack,
                icon = { Text("⌂") },
                label = { Text("Control") },
            )
            NavigationBarItem(
                selected = true,
                onClick = {},
                icon = { Text("◎") },
                label = { Text("Radar") },
            )
        }
    }
}

@Composable
private fun RadarStatusCard(
    locationFix: GeoFix?,
    fixIsFresh: Boolean,
    accelSample: SensorSample?,
    accelIsFresh: Boolean,
    gyroSample: SensorSample?,
    gyroIsFresh: Boolean,
    notices: List<String>,
    onRequestLocation: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(containerColor = Slate),
        shape = RoundedCornerShape(16.dp),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(
                if (fixIsFresh) "GPS LOCKED · ±${locationFix?.accuracyMeters?.toInt()} m"
                else "WAITING FOR ACCURATE GPS",
                color = if (fixIsFresh) Emerald else Amber,
                fontWeight = FontWeight.Bold,
            )
            locationFix?.let {
                Text(
                    "%.5f, %.5f".format(it.latitude, it.longitude),
                    color = TextSecondary,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            Text(
                "Accelerometer: ${accelSample?.norm?.let { "%.2f m/s²".format(it) } ?: "waiting"}" +
                    if (accelIsFresh) " · LIVE" else "",
                color = TextSecondary,
                style = MaterialTheme.typography.bodySmall,
            )
            Text(
                "Gyroscope: ${gyroSample?.norm?.let { "%.3f rad/s".format(it) } ?: "waiting"}" +
                    if (gyroIsFresh) " · LIVE" else "",
                color = TextSecondary,
                style = MaterialTheme.typography.bodySmall,
            )
            if (locationFix == null) {
                OutlinedButton(onClick = onRequestLocation) {
                    Text("Allow GPS location", color = Emerald)
                }
            }
            notices.forEach { notice ->
                Text(notice, color = Amber, style = MaterialTheme.typography.bodySmall)
            }
        }
    }
}

@Composable
private fun GeoMissionCard(
    mission: GeoMission,
    selected: Boolean,
    alreadySubmitted: Boolean,
    onSelect: () -> Unit,
) {
    Card(
        onClick = onSelect,
        modifier = Modifier.fillMaxWidth(),
        colors = CardDefaults.cardColors(
            containerColor = if (selected) Emerald.copy(alpha = 0.14f) else Slate,
        ),
        shape = RoundedCornerShape(16.dp),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(mission.category, color = if (selected) Emerald else TextSecondary, fontWeight = FontWeight.Bold)
                Text("₹${mission.payoutInr}", color = Amber, fontWeight = FontWeight.Bold)
            }
            Text(mission.title, color = MaterialTheme.colorScheme.onBackground, fontWeight = FontWeight.SemiBold)
            Text(mission.description, color = TextSecondary, style = MaterialTheme.typography.bodySmall)
            Text(
                "%.0f m away · %d m geofence%s".format(
                    mission.distanceMeters,
                    mission.radiusMeters,
                    if (alreadySubmitted) " · submitted" else "",
                ),
                color = if (alreadySubmitted) Amber else TextSecondary,
                style = MaterialTheme.typography.labelSmall,
            )
        }
    }
}

@Composable
private fun RadarInfoCard(text: String, onDismiss: (() -> Unit)? = null) {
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
