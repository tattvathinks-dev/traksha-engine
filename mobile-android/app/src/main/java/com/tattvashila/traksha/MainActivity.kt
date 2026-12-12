package com.tattvashila.traksha

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import com.tattvashila.traksha.ui.TrakshaApp
import com.tattvashila.traksha.ui.theme.TrakshaTheme

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            TrakshaTheme {
                TrakshaApp()
            }
        }
    }
}
