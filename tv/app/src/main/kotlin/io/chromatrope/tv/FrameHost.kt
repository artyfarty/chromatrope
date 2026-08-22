package io.chromatrope.tv

import android.content.Context
import android.graphics.Color
import android.os.Handler
import android.os.Looper
import android.view.View
import android.widget.FrameLayout
import io.chromatrope.tv.scene.NativeSurface

/**
 * Holds whichever renderer is drawing, and swaps it when the brain changes its mind.
 *
 * Both ways into this app — the screensaver and the ordinary activity — need exactly this and
 * nothing else, so they share it rather than each growing their own copy that drifts.
 *
 * Nothing is asked of the brain before the first pixel. The renderer that starts is the one that
 * was right last time; whichever one that is reports what the brain actually wants as soon as it
 * has read a plan, and if that differs, the swap happens then. A television that has to complete a
 * round trip before it can draw is a black rectangle at the exact moment a room goes quiet.
 */
class FrameHost(private val context: Context) {

    private val main = Handler(Looper.getMainLooper())

    /** What to put on screen. Black underneath, so a swap is never a flash of white. */
    val container: FrameLayout = FrameLayout(context).apply { setBackgroundColor(Color.BLACK) }

    private var surface: FrameSurface? = null
    private var engine: String = ""
    private var running = false

    val interactive: Boolean get() = surface?.interactive == true

    /** Attaches a renderer. Returns false when nobody has said where the brain is yet. */
    fun begin(): Boolean {
        if (Config.baseUrl(context).isEmpty()) return false
        attach(Config.engine(context))
        return true
    }

    fun handleKey(keyCode: Int): Boolean = surface?.handleKey(keyCode) == true

    fun resume() {
        running = true
        surface?.resume()
    }

    fun pause() {
        running = false
        surface?.pause()
    }

    fun destroy() {
        surface?.destroy()
        surface = null
        container.removeAllViews()
    }

    /**
     * What the brain says should be drawing this frame.
     *
     * A pin wins: a device that has been told what it is has been told by somebody who could see
     * it, and the brain's setting is one number for a house that may hold two very different
     * televisions.
     */
    private fun onEngine(wanted: String) {
        Config.rememberEngine(context, wanted)
        if (Config.pinnedEngine(context) != null || wanted == engine) return
        main.post { attach(wanted) }
    }

    private fun attach(wanted: String) {
        surface?.destroy()
        container.removeAllViews()

        engine = wanted
        val next = when (wanted) {
            Config.ENGINE_NATIVE -> NativeSurface(context, ::onEngine)
            // Anything else is the renderer every client can run. An engine name nobody here
            // recognises must not be a black screen.
            else -> WebSurface(context, Config.frameUrl(context) ?: return, ::onEngine)
        }
        surface = next
        container.addView(
            next.view,
            FrameLayout.LayoutParams(
                FrameLayout.LayoutParams.MATCH_PARENT,
                FrameLayout.LayoutParams.MATCH_PARENT,
            ),
        )
        if (running) next.resume()
    }

    /**
     * Shown before anyone has said where the brain is. A television cannot reasonably be typed
     * into, so this explains the one adb command that configures it rather than pretending to be a
     * settings screen.
     */
    fun setupMessage(): View = android.widget.TextView(context).apply {
        setBackgroundColor(Color.BLACK)
        setTextColor(Color.WHITE)
        gravity = android.view.Gravity.CENTER
        textSize = 18f
        text = context.getString(R.string.setup_hint, context.packageName)
    }
}
