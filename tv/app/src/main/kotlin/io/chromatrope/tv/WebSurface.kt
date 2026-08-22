package io.chromatrope.tv

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Color
import android.os.Handler
import android.os.Looper
import android.view.KeyEvent
import android.webkit.CookieManager
import android.webkit.JavascriptInterface
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient

/**
 * The web renderer: a WebView pointed at the player the brain serves.
 *
 * The same renderer the browser console previews with, which is why it exists at all — it lets the
 * look be developed in a browser and measured on the television without writing it twice. It is
 * also the only renderer a browser can run, which makes it the fallback that always works.
 *
 * @param onEngine what the page says the brain wants drawing this frame. The page cannot replace
 *   itself with a native renderer, so it says so and the host does the swap.
 */
@SuppressLint("SetJavaScriptEnabled")
class WebSurface(
    private val context: Context,
    url: String,
    private val onEngine: (String) -> Unit,
) : FrameSurface {

    private val main = Handler(Looper.getMainLooper())

    @Volatile
    private var usingPad = false

    override val interactive: Boolean get() = usingPad

    private val web = WebView(context).apply {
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

    override val view: WebView get() = web

    init {
        web.addJavascriptInterface(Host(), "ChromatropeHost")
        handToPage(url)
        web.loadUrl(url)
    }

    /**
     * Gives the page this screen's credential, if it already has one.
     *
     * The two renderers keep it in different places — a cookie jar and the app's preferences — and
     * a screen that switched from one to the other would otherwise ask to be paired again and
     * leave an orphaned entry behind. Whichever one is running, this is the same screen.
     */
    private fun handToPage(url: String) {
        val token = Config.token(context) ?: return
        val jar = CookieManager.getInstance()
        jar.setAcceptCookie(true)
        // A decade, matching what the brain sets. Path and lifetime have to be spelled out: a
        // cookie written without them is a session cookie, and a television that has to be paired
        // again after every reboot is worse than one that was never paired.
        jar.setCookie(url, "chromatrope_device=$token; Path=/; Max-Age=${10 * 365 * 24 * 3600}")
        jar.flush()
    }

    /**
     * The page's end of the bridge. Deliberately small: the less of the host a page can reach, the
     * less a compromised brain could do with it.
     *
     * Public on purpose — the WebView bridge invokes these by reflection, and a method on a
     * non-public class fails at call time rather than at build time, which is a bad way to find out.
     * Both arrive on a background thread, so both hop to the main one.
     */
    inner class Host {
        @JavascriptInterface
        fun setInteractive(on: Boolean) {
            usingPad = on
        }

        @JavascriptInterface
        fun setEngine(name: String) {
            main.post { onEngine(name) }
        }

        /** The page has just been let in. Keep it where the other renderer will look. */
        @JavascriptInterface
        fun setToken(token: String) {
            main.post { Config.setToken(context, token) }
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
    override fun handleKey(keyCode: Int): Boolean {
        val name = when (keyCode) {
            KeyEvent.KEYCODE_DPAD_UP -> "up"
            KeyEvent.KEYCODE_DPAD_DOWN -> "down"
            KeyEvent.KEYCODE_DPAD_RIGHT, KeyEvent.KEYCODE_MEDIA_NEXT -> "right"
            KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_MEDIA_PREVIOUS -> "left"
            KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_ENTER,
            KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE -> "ok"
            // Back reaches the page only while it is using the pad; otherwise it keeps its usual
            // meaning and the caller ends the dream.
            KeyEvent.KEYCODE_BACK -> if (usingPad) "back" else return false
            else -> return false
        }
        web.evaluateJavascript("frameKey('$name')", null)
        return true
    }

    override fun resume() = web.onResume()

    override fun pause() = web.onPause()

    /** A WebView left alive keeps a renderer process with it. */
    override fun destroy() {
        usingPad = false
        web.loadUrl("about:blank")
        web.stopLoading()
        web.destroy()
    }
}
