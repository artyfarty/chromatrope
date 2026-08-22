package io.chromatrope.tv

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Color
import android.view.KeyEvent
import android.webkit.JavascriptInterface
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient

/**
 * The surface the photographs are drawn on.
 *
 * Today that is a WebView pointed at the brain's player — the same renderer the browser console
 * previews with, which is why it exists at all: it lets the look be developed in a browser and
 * measured on the television without writing it twice. Whether it stays is a question for the
 * numbers this build is meant to produce (docs/adr/0001-rendering-engine.md).
 */
object FrameView {

    /**
     * Whether the page is currently driving the widgets rather than the slideshow.
     *
     * The shell has to know, because Back means two different things: "stop adjusting the
     * thermostat" while the page is interactive, and "wake the television up" otherwise. Only the
     * page knows which mode it is in, and `evaluateJavascript` answers asynchronously while
     * `dispatchKeyEvent` has to decide now — so the page tells the shell when the mode changes and
     * the shell remembers.
     */
    @Volatile
    private var interactive = false

    @SuppressLint("SetJavaScriptEnabled")
    fun create(context: Context): WebView = WebView(context).apply {
        setBackgroundColor(Color.BLACK)
        interactive = false

        // A screensaver has no address bar, so anything that navigates away is a bug rather than a
        // journey: keep every load inside this view.
        webViewClient = WebViewClient()

        settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true // the player remembers which screen it is

            // The player fills the screen exactly; there is nothing to zoom or scroll to, and a
            // remote control cannot do either.
            setSupportZoom(false)
            builtInZoomControls = false
            displayZoomControls = false
            loadWithOverviewMode = false
            useWideViewPort = false

            mediaPlaybackRequiresUserGesture = false
            cacheMode = WebSettings.LOAD_DEFAULT
        }

        addJavascriptInterface(Host(), "ChromatropeHost")

        isVerticalScrollBarEnabled = false
        isHorizontalScrollBarEnabled = false
        isFocusable = true
    }

    /**
     * The page's end of the bridge. Deliberately one method: the less of the host a page can reach,
     * the less a compromised brain could do with it.
     *
     * Public on purpose — the WebView bridge invokes these by reflection, and a method on a
     * non-public class fails at call time rather than at build time, which is a bad way to find out.
     */
    class Host {
        @JavascriptInterface
        fun setInteractive(on: Boolean) {
            interactive = on
        }
    }

    /**
     * Translates the remote into the player's own controls.
     *
     * Handled here rather than in the page because a television's directional pad arrives as key
     * events to the host, and the page has no way to hear them until it has focus — which, on a
     * screensaver, it may never take.
     *
     * Every direction goes to one entry point in the page, which decides what it means: moving
     * through photographs when the slideshow has the pad, moving through widgets when they do. The
     * shell does not need to know which; it only needs to know about Back.
     */
    fun handleKey(web: WebView, keyCode: Int): Boolean {
        val name = when (keyCode) {
            KeyEvent.KEYCODE_DPAD_UP -> "up"
            KeyEvent.KEYCODE_DPAD_DOWN -> "down"
            KeyEvent.KEYCODE_DPAD_RIGHT, KeyEvent.KEYCODE_MEDIA_NEXT -> "right"
            KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_MEDIA_PREVIOUS -> "left"
            KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_ENTER,
            KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE -> "ok"
            // Back reaches the page only while it is using the pad; otherwise it keeps its usual
            // meaning and the caller ends the dream.
            KeyEvent.KEYCODE_BACK -> if (interactive) "back" else return false
            else -> return false
        }
        web.evaluateJavascript("frameKey('$name')", null)
        return true
    }

    /** Releases the view's own resources; a WebView left alive keeps a renderer process with it. */
    fun destroy(web: WebView) {
        interactive = false
        web.loadUrl("about:blank")
        web.stopLoading()
        web.destroy()
    }
}
