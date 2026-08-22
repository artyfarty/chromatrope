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

    /** The player URL, or null when nothing has been configured yet. */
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
