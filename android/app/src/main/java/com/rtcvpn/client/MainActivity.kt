package com.rtcvpn.client

import android.os.Bundle
import android.widget.*
import androidx.appcompat.app.AppCompatActivity
import java.io.File
import java.io.FileOutputStream

class MainActivity : AppCompatActivity() {

    private lateinit var logText: TextView
    private lateinit var statusText: TextView
    private lateinit var myNumber: EditText
    private lateinit var serverNumber: EditText
    private lateinit var btn: Button

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)

        logText = findViewById(R.id.logText)
        statusText = findViewById(R.id.statusText)
        myNumber = findViewById(R.id.myNumber)
        serverNumber = findViewById(R.id.serverNumber)
        btn = findViewById(R.id.btnConnect)

        btn.setOnClickListener {
            startClient()
        }
    }

    private fun startClient() {
        try {
            log("Conectando...")
            statusText.text = "CONECTANDO..."

            val outFile = File(filesDir, "client-bin")

            // Copiar el binario desde assets si no existe
            if (!outFile.exists()) {
                assets.open("client-arm").use { input ->
                    FileOutputStream(outFile).use { output ->
                        input.copyTo(output)
                    }
                }
            }

            // ESTO ES LO QUE FALTABA - darle permiso de ejecutar
            outFile.setExecutable(true, false)
            outFile.setReadable(true, false)
            outFile.setWritable(true, false)
            Runtime.getRuntime().exec("chmod 755 ${outFile.absolutePath}").waitFor()

            log("Motor arrancado...")
            log("Binario: ${outFile.absolutePath}")
            log("Ejecutable: ${outFile.canExecute()}")

            val pb = ProcessBuilder(outFile.absolutePath, "--help")
            pb.redirectErrorStream(true)
            val proc = pb.start()
            val output = proc.inputStream.bufferedReader().readText()
            log(output)
            statusText.text = "CONECTADO (prueba)"

        } catch (e: Exception) {
            log("Error: ${e.message}")
            statusText.text = "ERROR"
        }
    }

    private fun log(msg: String) {
        runOnUiThread {
            logText.append("\n• $msg")
        }
    }
}
