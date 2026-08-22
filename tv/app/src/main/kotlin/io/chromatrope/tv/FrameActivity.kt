package io.chromatrope.tv

import android.app.Activity
import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import android.view.Gravity
import android.view.KeyEvent
import android.view.View
import android.view.WindowManager
import android.webkit.WebView
import android.widget.TextView

/**
 * The player as an ordinary full-screen app.
 *
 * Not a fallback: Google TV has blocked third-party screensavers since 2022, so on that hardware
 * this is the only way in — launched by a remote-mapping app or by hand. It also makes the thing
 * testable without waiting for a device to go idle.
 */
class FrameActivity : Activity() {

    private var web: WebView? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        goFullscreen()

        // Configuration arrives by intent so a device can be set up over adb without a keyboard:
        //   am start -n <pkg>/.FrameActivity -e url http://host:8477 [-e device living-room]
        intent?.getStringExtra("url")?.let { Config.setBaseUrl(this, it) }
        intent?.getStringExtra("device")?.let { Config.setDeviceName(this, it) }

        val url = Config.frameUrl(this)
        if (url == null) {
            setContentView(setupMessage())
            return
        }

        val view = FrameView.create(this)
        web = view
        setContentView(view)
        view.loadUrl(url)
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent?): Boolean {
        val view = web
        if (view != null && FrameView.handleKey(view, keyCode)) return true
        return super.onKeyDown(keyCode, event)
    }

    override fun onDestroy() {
        web?.let { FrameView.destroy(it) }
        web = null
        super.onDestroy()
    }

    private fun goFullscreen() {
        @Suppress("DEPRECATION")
        window.decorView.systemUiVisibility = (
            View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                or View.SYSTEM_UI_FLAG_FULLSCREEN
                or View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                or View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                or View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
            )
    }

    /**
     * Shown before anyone has said where the brain is. A television cannot reasonably be typed
     * into, so this explains the one adb command that configures it rather than pretending to be a
     * settings screen.
     */
    private fun setupMessage(): View = TextView(this).apply {
        setBackgroundColor(Color.BLACK)
        setTextColor(Color.WHITE)
        gravity = Gravity.CENTER
        textSize = 18f
        text = getString(R.string.setup_hint, packageName)
    }

    companion object {
        /** Starts the player, used by the dream when a device refuses to run dreams at all. */
        fun intent(from: android.content.Context): Intent =
            Intent(from, FrameActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }
}
