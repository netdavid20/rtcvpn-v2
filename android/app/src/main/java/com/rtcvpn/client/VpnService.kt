package com.rtcvpn.client

import android.app.*
import android.content.Intent
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import java.io.File
import java.io.FileOutputStream

class VpnService : Service() {

    companion object {
        var onLog: ((String) -> Unit)? = null
        const val CH_ID = "rtcvpn_conn"
    }

    private var process: Process? = null
    private var logThread: Thread? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            "STOP" -> {
                stopEngine()
                stopForeground(true)
                stopSelf()
                return START_NOT_STICKY
            }
            "START" -> {
                val phone = intent.getStringExtra("phone") ?: return START_NOT_STICKY
                val server = intent.getStringExtra("server") ?: return START_NOT_STICKY
                startForeground(1, buildNotif("Conectando...", "Conectando con $server"))
                Thread { runEngine(phone, server) }.start()
                return START_STICKY
            }
        }
        return START_STICKY
    }

    private fun buildNotif(title: String, text: String): Notification {
        if (Build.VERSION.SDK_INT >= 26) {
            val ch = NotificationChannel(CH_ID, "RTCVPN Conexión", NotificationManager.IMPORTANCE_LOW)
            ch.description = "Muestra que RTCVPN está conectado"
            getSystemService(NotificationManager::class.java).createNotificationChannel(ch)
        }
        val pi = PendingIntent.getActivity(this, 0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        return NotificationCompat.Builder(this, CH_ID)
            .setSmallIcon(android.R.drawable.stat_sys_data_bluetooth)
            .setContentTitle("🚀 RTCVPN - $title")
            .setContentText(text)
            .setOngoing(true)
            .setContentIntent(pi)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .build()
    }

    private fun runEngine(phone: String, server: String) {
        try {
            val bin = File(filesDir, "client-bin")
            if (!bin.exists()) {
                // Copiar binario desde assets (lo pone el workflow al compilar)
                assets.open("client-arm").use { inp ->
                    FileOutputStream(bin).use { out -> inp.copyTo(out) }
                }
            }
            bin.setExecutable(true)
            log("Motor arrancado...")
            process = ProcessBuilder(bin.absolutePath, phone, server)
                .redirectErrorStream(true)
                .start()
            // Actualizar notificación a conectado cuando salga SOCKS5
            val nm = getSystemService(NotificationManager::class.java)
            process!!.inputStream.bufferedReader().useLines { lines ->
                lines.forEach { line ->
                    log(line)
                    if (line.contains("SOCKS5")) {
                        nm.notify(1, buildNotif("CONECTADO ✅", "SOCKS 127.0.0.1:1080 • Toca para abrir"))
                    }
                }
            }
        } catch (e: Exception) {
            log("Error: ${e.message}")
        }
    }

    private fun log(s: String) {
        onLog?.invoke(s)
    }

    private fun stopEngine() {
        try { process?.destroy() } catch (_: Exception) {}
        process = null
        log("Motor detenido")
    }

    override fun onDestroy() {
        stopEngine()
        super.onDestroy()
    }
}
