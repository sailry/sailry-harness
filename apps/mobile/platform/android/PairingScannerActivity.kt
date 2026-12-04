package com.sailry.mobile.pairing

import android.app.Activity
import android.content.Intent
import com.google.zxing.client.android.Intents
import com.journeyapps.barcodescanner.ScanOptions
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

/** Mobile shells share a camera-only QR reader; Link validates the invitation. */
open class PairingScannerActivity : FlutterActivity() {
    private val scanRequest = 6241
    private var pending: MethodChannel.Result? = null
    private var channel: MethodChannel? = null

    override fun configureFlutterEngine(engine: FlutterEngine) {
        super.configureFlutterEngine(engine)
        channel = MethodChannel(engine.dartExecutor.binaryMessenger, "sailry/pairing_scanner").apply {
            setMethodCallHandler { call, result ->
                when {
                    call.method != "scan" -> result.notImplemented()
                    pending != null -> result.error("busy", null, null)
                    else -> {
                        val options = ScanOptions().setDesiredBarcodeFormats(ScanOptions.QR_CODE)
                            .setOrientationLocked(true)
                            .setPrompt(call.arguments as? String).setBeepEnabled(false)
                        pending = result
                        try {
                            startActivityForResult(options.createScanIntent(this@PairingScannerActivity), scanRequest)
                        } catch (e: RuntimeException) {
                            pending = null
                            result.error("camera_unavailable", null, null)
                        }
                    }
                }
            }
        }
    }

    @Deprecated("FlutterActivity handles child activity results here")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode == scanRequest) {
            val result = pending
            pending = null
            if (data?.getBooleanExtra(Intents.Scan.MISSING_CAMERA_PERMISSION, false) == true) {
                result?.error("camera_unavailable", null, null)
            } else {
                result?.success(if (resultCode == Activity.RESULT_OK) data?.getStringExtra(Intents.Scan.RESULT) else null)
            }
        } else {
            super.onActivityResult(requestCode, resultCode, data)
        }
    }

    override fun cleanUpFlutterEngine(engine: FlutterEngine) {
        pending?.success(null)
        pending = null
        channel?.setMethodCallHandler(null)
        channel = null
        super.cleanUpFlutterEngine(engine)
    }
}
