package com.rtcvpn.client

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color
import android.os.Build
import android.os.Bundle
import android.view.Gravity
import android.widget.*
import androidx.appcompat.app.AppCompatActivity
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat

class MainActivity : AppCompatActivity() {

    private lateinit var phoneInput: EditText
    private lateinit var serverInput: EditText
    private lateinit var connectBtn: Button
    private lateinit var statusText: TextView
    private lateinit var statusDot: TextView
    private lateinit var logText: TextView
    private var isConnected = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)

        if (Build.VERSION.SDK_INT >= 33) {
            if (ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                ActivityCompat.requestPermissions(this, arrayOf(Manifest.permission.POST_NOTIFICATIONS), 1)
            }
        }

        val prefs = getSharedPreferences("rtcvpn", MODE_PRIVATE)
        val scroll = ScrollView(this)
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(48, 48, 48, 48)
            setBackgroundColor(Color.parseColor("#0F172A"))
            gravity = Gravity.CENTER_HORIZONTAL
        }

        val title = TextView(this).apply {
            text = "🚀 RTCVPN"
            textSize = 36f
            setTextColor(Color.WHITE)
            gravity = Gravity.CENTER
            setTypeface(null, android.graphics.Typeface.BOLD)
        }
        val subtitle = TextView(this).apply {
            text = "Internet por ToDus • Sin megas"
            textSize = 14f
            setTextColor(Color.parseColor("#94A3B8"))
            gravity = Gravity.CENTER
        }

        statusDot = TextView(this).apply {
            text = "● DESCONECTADO"
            textSize = 16f
            setTextColor(Color.parseColor("#F87171"))
            gravity = Gravity.CENTER
            setPadding(0, 32, 0, 8)
            setTypeface(null, android.graphics.Typeface.BOLD)
        }
        statusText = TextView(this).apply {
            text = "Listo para conectar"
            textSize = 13f
            setTextColor(Color.parseColor("#CBD5E1"))
            gravity = Gravity.CENTER
            setPadding(0, 0, 0, 32)
        }

        fun label(t: String) = TextView(this).apply {
            text = t
            setTextColor(Color.parseColor("#E2E8F0"))
            textSize = 14f
            setPadding(0, 16, 0, 8)
        }
        fun input(hint: String, saved: String) = EditText(this).apply {
            this.hint = hint
            setText(saved)
            setHintTextColor(Color.parseColor("#64748B"))
            setTextColor(Color.WHITE)
            setBackgroundColor(Color.parseColor("#1E293B"))
            setPadding(32, 28, 32, 28)
            inputType = android.text.InputType.TYPE_CLASS_PHONE
        }

        phoneInput = input("Tu número: 5355551234", prefs.getString("phone", "") ?: "")
        serverInput = input("Número servidor: 5355555678", prefs.getString("server", "") ?: "")

        connectBtn = Button(this).apply {
            text = "🔌 CONECTAR"
            textSize = 18f
            setTextColor(Color.WHITE)
            setBackgroundColor(Color.parseColor("#22C55E"))
            setPadding(0, 32, 0, 32)
        }
        val params = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT)
        params.topMargin = 32
        connectBtn.layoutParams = params

        logText = TextView(this).apply {
            text = "Logs:\n"
            setTextColor(Color.parseColor("#86EFAC"))
            textSize = 12f
            setPadding(24, 24, 24, 24)
            setBackgroundColor(Color.parseColor("#020617"))
        }
        val logScroll = ScrollView(this).apply {
            addView(logText)
            layoutParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 500).apply { topMargin = 32 }
        }

        connectBtn.setOnClickListener {
            val phone = phoneInput.text.toString().trim()
            val server = serverInput.text.toString().trim()
            if (phone.length < 8 || server.length < 8) {
                Toast.makeText(this, "Pon los 2 números completos", Toast.LENGTH_SHORT).show()
                return@setOnClickListener
            }
            prefs.edit().putString("phone", phone).putString("server", server).apply()
            if (!isConnected) {
                val i = Intent(this, VpnService::class.java).apply {
                    putExtra("phone", phone)
                    putExtra("server", server)
                    action = "START"
                }
                if (Build.VERSION.SDK_INT >= 26) startForegroundService(i) else startService(i)
                isConnected = true
                connectBtn.text = "⛔ DESCONECTAR"
                connectBtn.setBackgroundColor(Color.parseColor("#EF4444"))
                statusDot.text = "● CONECTANDO..."
                statusDot.setTextColor(Color.parseColor("#FACC15"))
                statusText.text = "Conectando con $server..."
                addLog("Conectando...")
            } else {
                val i = Intent(this, VpnService::class.java).apply { action = "STOP" }
                startService(i)
                isConnected = false
                connectBtn.text = "🔌 CONECTAR"
                connectBtn.setBackgroundColor(Color.parseColor("#22C55E"))
                statusDot.text = "● DESCONECTADO"
                statusDot.setTextColor(Color.parseColor("#F87171"))
                statusText.text = "Desconectado"
                addLog("Desconectado")
            }
        }

        root.addView(title)
        root.addView(subtitle)
        root.addView(statusDot)
        root.addView(statusText)
        root.addView(label("📱 Tu número ToDus"))
        root.addView(phoneInput)
        root.addView(label("🖥️ Número del servidor"))
        root.addView(serverInput)
        root.addView(connectBtn)
        root.addView(logScroll)
        scroll.addView(root)
        setContentView(scroll)

        // Actualizar estado si el servicio ya corre
        VpnService.onLog = { msg -> runOnUiThread { addLog(msg); updateStatus(msg) } }
    }

    private fun updateStatus(msg: String) {
        if (msg.contains("SOCKS5") || msg.contains("WebRTC conectado")) {
            statusDot.text = "● CONECTADO"
            statusDot.setTextColor(Color.parseColor("#22C55E"))
            statusText.text = "Conectado • SOCKS 127.0.0.1:1080"
        }
    }

    private fun addLog(s: String) {
        logText.append("• $s\n")
    }
}
