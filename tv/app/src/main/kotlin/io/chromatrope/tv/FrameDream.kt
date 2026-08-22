package io.chromatrope.tv

import android.service.dreams.DreamService
import android.view.KeyEvent
import android.webkit.WebView

/**
 * The screensaver proper: what Android starts when the television has been left alone.
 *
 * Interactive on purpose. A dream normally exits on the first sign of life, which would make the
 * remote useless — but a photo frame is something people look at and then want to move through, so
 * the directional pad has to reach the player instead of dismissing it.
 */
class FrameDream : DreamService() {

    private var web: WebView? = null

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        isFullscreen = true
        isScreenBright = true
        isInteractive = true

        val url = Config.frameUrl(this)
        if (url == null) {
            // Nothing configured yet. Finishing immediately is better than a black rectangle
            // nobody can explain.
            finish()
            return
        }

        val view = FrameView.create(this)
        web = view
        setContentView(view)
        view.loadUrl(url)
    }

    override fun onDreamingStopped() {
        // Stop the work as soon as the dream ends rather than at detach: a WebView left running
        // keeps decoding and animating behind whatever the viewer switched to.
        web?.onPause()
        super.onDreamingStopped()
    }

    override fun onDreamingStarted() {
        super.onDreamingStarted()
        web?.onResume()
    }

    override fun onDetachedFromWindow() {
        web?.let { FrameView.destroy(it) }
        web = null
        super.onDetachedFromWindow()
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        val view = web
        if (event.action == KeyEvent.ACTION_DOWN && view != null &&
            FrameView.handleKey(view, event.keyCode)
        ) {
            return true
        }
        // Anything the player does not use ends the dream, which is what a viewer reaching for the
        // remote almost always means.
        if (event.action == KeyEvent.ACTION_DOWN && event.keyCode == KeyEvent.KEYCODE_BACK) {
            finish()
            return true
        }
        return super.dispatchKeyEvent(event)
    }
}
