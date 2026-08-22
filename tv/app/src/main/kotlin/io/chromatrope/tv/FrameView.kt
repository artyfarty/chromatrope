package io.chromatrope.tv

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Color
import android.view.KeyEvent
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

    @SuppressLint("SetJavaScriptEnabled")
    fun create(context: Context): WebView = WebView(context).apply {
        setBackgroundColor(Color.BLACK)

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

        isVerticalScrollBarEnabled = false
        isHorizontalScrollBarEnabled = false
        isFocusable = true
    }

    /**
     * Translates the remote into the player's own controls.
     *
     * Handled here rather than in the page because a television's directional pad arrives as key
     * events to the host, and the page has no way to hear them until it has focus — which, on a
     * screensaver, it may never take.
     */
    fun handleKey(web: WebView, keyCode: Int): Boolean = when (keyCode) {
        KeyEvent.KEYCODE_DPAD_RIGHT, KeyEvent.KEYCODE_MEDIA_NEXT -> {
            web.evaluateJavascript("frameNext(1)", null)
            true
        }
        KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_MEDIA_PREVIOUS -> {
            web.evaluateJavascript("frameNext(-1)", null)
            true
        }
        KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE -> {
            web.evaluateJavascript("framePause()", null)
            true
        }
        else -> false
    }

    /** Releases the view's own resources; a WebView left alive keeps a renderer process with it. */
    fun destroy(web: WebView) {
        web.loadUrl("about:blank")
        web.stopLoading()
        web.destroy()
    }
}
