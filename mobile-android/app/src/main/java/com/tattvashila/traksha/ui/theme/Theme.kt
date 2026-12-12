package com.tattvashila.traksha.ui.theme

import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable

private val TrakshaColorScheme = darkColorScheme(
    primary = Emerald,
    onPrimary = Charcoal,
    secondary = Amber,
    onSecondary = Charcoal,
    background = Charcoal,
    onBackground = TextPrimary,
    surface = Slate,
    onSurface = TextPrimary,
    surfaceVariant = SlateElevated,
    onSurfaceVariant = TextSecondary,
    error = ErrorRed,
    onError = Charcoal,
)

@Composable
fun TrakshaTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = TrakshaColorScheme,
        typography = TrakshaTypography,
        content = content,
    )
}
