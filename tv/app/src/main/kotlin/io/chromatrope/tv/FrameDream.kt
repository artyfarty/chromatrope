package io.chromatrope.tv

import android.service.dreams.DreamService
import android.view.KeyEvent

/**
 * The screensaver proper: what Android starts when the television has been left alone.
 *
 * Interactive on purpose. A dream normally exits on the first sign of life, which would make the
 * remote useless — but a photo frame is something people look at and then want to move through, so
 * the directional pad has to reach the renderer instead of dismissing it.
 */
class FrameDream : DreamService() {

    private var host: FrameHost? = null

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        isFullscreen = true
        isScreenBright = true
        isInteractive = true

        val frame = FrameHost(this)
        if (!frame.begin()) {
            // Nothing configured yet. Finishing immediately is better than a black rectangle
            // nobody can explain.
            finish()
            return
        }
        host = frame
        setContentView(frame.container)
    }

    override fun onDreamingStopped() {
        // Stop the work as soon as the dream ends rather than at detach: a renderer left running
        // keeps decoding and animating behind whatever the viewer switched to.
        host?.pause()
        super.onDreamingStopped()
    }

    override fun onDreamingStarted() {
        super.onDreamingStarted()
        host?.resume()
    }

    override fun onDetachedFromWindow() {
        host?.destroy()
        host = null
        super.onDetachedFromWindow()
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (event.action == KeyEvent.ACTION_DOWN && host?.handleKey(event.keyCode) == true) {
            return true
        }
        // Anything the renderer does not use ends the dream, which is what a viewer reaching for
        // the remote almost always means.
        if (event.action == KeyEvent.ACTION_DOWN && event.keyCode == KeyEvent.KEYCODE_BACK) {
            finish()
            return true
        }
        return super.dispatchKeyEvent(event)
    }
}
