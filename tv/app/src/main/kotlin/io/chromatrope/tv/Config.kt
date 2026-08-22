package io.chromatrope.tv

import android.content.Context
import android.net.Uri
import android.os.Build

/**
 * Where the brain lives, and what this screen calls itself.
 *
 * The client holds no credentials of any kind: it needs one URL, and everything else — the library,
 * the selection, the image bytes — arrives from the brain. That is the whole reason a television in
 * a living room can be treated as untrusted.
 */
object Config {
    private const val PREFS = "chromatrope"
    private const val KEY_BASE = "brain_url"
    private const val KEY_DEVICE = "device"
    private const val KEY_PINNED_ENGINE = "engine_pinned"
    private const val KEY_LAST_ENGINE = "engine_last"
    private const val KEY_TOKEN = "device_token"

    /** The renderers this client can be. See docs/adr/0001-rendering-engine.md. */
    const val ENGINE_WEB = "web"
    const val ENGINE_NATIVE = "native"

    /** The brain's base address, e.g. `http://host:8477`. Empty until configured. */
    fun baseUrl(context: Context): String =
        prefs(context).getString(KEY_BASE, "").orEmpty().trimEnd('/')

    fun setBaseUrl(context: Context, url: String) {
        prefs(context).edit().putString(KEY_BASE, url.trim().trimEnd('/')).apply()
    }

    /**
     * A stable name for this screen, so shared playback history can tell two televisions apart.
     * Defaults to the device model, which is recognisable in the console without anyone naming it.
     */
    fun deviceName(context: Context): String =
        prefs(context).getString(KEY_DEVICE, null)
            ?: Build.MODEL.ifBlank { "android-tv" }.replace(' ', '-').lowercase()

    fun setDeviceName(context: Context, name: String) {
        prefs(context).edit().putString(KEY_DEVICE, name.trim()).apply()
    }

    /**
     * Which renderer this device insists on, or null to follow the brain.
     *
     * The brain's setting is one number for the house, and a house can hold a Shield that runs the
     * web player perfectly well and a stick that cannot. Pinning is how the odd one out says so,
     * and it is set the same way everything else on a television is — by intent, over adb.
     */
    fun pinnedEngine(context: Context): String? =
        prefs(context).getString(KEY_PINNED_ENGINE, null).takeUnless { it.isNullOrEmpty() }

    /** `auto` (or anything unrecognised) means "follow the brain" rather than "fail". */
    fun setPinnedEngine(context: Context, name: String?) {
        val pin = when (name?.trim()?.lowercase()) {
            ENGINE_WEB -> ENGINE_WEB
            ENGINE_NATIVE -> ENGINE_NATIVE
            else -> ""
        }
        prefs(context).edit().putString(KEY_PINNED_ENGINE, pin).apply()
    }

    /**
     * Which renderer to start with.
     *
     * Nobody is asked. Starting means putting something on the screen, and a request to the brain
     * before the first pixel is a black rectangle for however long the network takes — which on a
     * screensaver, at the moment a room goes quiet, is exactly when it would be noticed. So the
     * last renderer that was right is the one that starts, and whichever renderer that turns out to
     * be reports what the brain actually wants as soon as it has read a plan. See [rememberEngine].
     */
    fun engine(context: Context): String =
        pinnedEngine(context)
            ?: prefs(context).getString(KEY_LAST_ENGINE, ENGINE_WEB).orEmpty()
                .ifEmpty { ENGINE_WEB }

    /** Records what the brain last said, for the next cold start. Ignored while pinned. */
    fun rememberEngine(context: Context, name: String) {
        if (name != ENGINE_WEB && name != ENGINE_NATIVE) return
        prefs(context).edit().putString(KEY_LAST_ENGINE, name).apply()
    }

    /**
     * What this screen was let in with, or null while it has not been.
     *
     * The one credential a television holds, and it is not anybody else's: the brain issued it to
     * this screen, an administrator approved it, and revoking it stops this screen and nothing
     * else. Immich, Home Assistant and Grafana credentials still live in the brain alone, which is
     * the property that lets a screen in a living room be treated as untrusted.
     */
    fun token(context: Context): String? =
        prefs(context).getString(KEY_TOKEN, null).takeUnless { it.isNullOrEmpty() }

    fun setToken(context: Context, token: String?) {
        prefs(context).edit().putString(KEY_TOKEN, token.orEmpty()).apply()
    }

    /** The player URL for the web renderer, or null when nothing has been configured yet. */
    fun frameUrl(context: Context): String? {
        val base = baseUrl(context)
        if (base.isEmpty()) return null
        return Uri.parse(base).buildUpon()
            .path("/frame")
            .appendQueryParameter("device", deviceName(context))
            .build()
            .toString()
    }

    private fun prefs(context: Context) =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
}
