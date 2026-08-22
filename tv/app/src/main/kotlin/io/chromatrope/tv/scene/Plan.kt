package io.chromatrope.tv.scene

import org.json.JSONArray
import org.json.JSONObject

/**
 * The render plan, as this renderer needs it.
 *
 * A deliberately partial reading of what the brain sends. The plan carries a great deal that
 * explains *why* a photograph was chosen — shares, what the sampler turned down, timings — and none
 * of that is any of a renderer's business. Fields this file does not name are ignored rather than
 * rejected, which is also what lets the brain grow the plan without an APK on a wall going dark.
 *
 * The shapes are plain data and the reading of them is a factory beside each. Keeping the two apart
 * is what lets the arithmetic that decides how a photograph moves be tested without a JSON parser,
 * an Android runtime or a television. See docs/brain-api.md for the whole of the plan.
 */

/** A detected face, already a fraction of the displayed image. */
data class Face(
    val x: Float,
    val y: Float,
    val w: Float,
    val h: Float,
    val area: Float,
    val person: String = "",
    val name: String = "",
) {
    companion object {
        fun from(o: JSONObject) = Face(
            x = o.optDouble("x", 0.0).toFloat(),
            y = o.optDouble("y", 0.0).toFloat(),
            w = o.optDouble("w", 0.0).toFloat(),
            h = o.optDouble("h", 0.0).toFloat(),
            area = o.optDouble("area", 0.0).toFloat(),
            person = o.optString("person"),
            name = o.optString("name"),
        )
    }
}

/**
 * One photograph in one pane.
 *
 * A slot and its companion are the same thing as far as drawing goes, which is the point: a pair is
 * not a special case of a slot, it is a slot with two panes in it.
 */
data class Photo(
    val assetId: String = "",
    val width: Int = 0,
    val height: Int = 0,
    val preview: String = "",
    val thumbnail: String = "",
    val takenAt: String = "",
    val faces: List<Face> = emptyList(),
) {
    companion object {
        fun from(o: JSONObject, base: String): Photo {
            val media = o.optJSONObject("media")
            return Photo(
                assetId = o.optString("asset_id"),
                width = o.optInt("width"),
                height = o.optInt("height"),
                preview = base + media?.optString("preview").orEmpty(),
                thumbnail = base + media?.optString("thumbnail").orEmpty(),
                takenAt = o.optString("taken_at"),
                faces = o.optJSONArray("faces").map(Face::from),
            )
        }
    }
}

/** One turn of the slideshow: a photograph, or two of them side by side. */
class Slot(
    val photo: Photo,
    val companion: Photo?,
    val source: String,
    val city: String,
    val country: String,
    /** What somebody has said about this photograph, so the menu can offer to take it back. */
    var verdict: String,
) {
    val panes: List<Photo> get() = if (companion == null) listOf(photo) else listOf(photo, companion)

    companion object {
        fun from(o: JSONObject, base: String) = Slot(
            photo = Photo.from(o, base),
            companion = o.optJSONObject("companion")?.let { Photo.from(it, base) },
            source = o.optString("source"),
            city = o.optString("city"),
            country = o.optString("country"),
            verdict = o.optString("verdict"),
        )
    }
}

/** A widget, as far as this renderer is concerned: the ones it can draw carry no entity at all. */
data class Widget(
    val type: String,
    val slot: String,
    val label: String = "",
    val format: String = "",
    val scale: Float = 1f,
) {
    companion object {
        fun from(o: JSONObject) = Widget(
            type = o.optString("type"),
            slot = o.optString("slot"),
            label = o.optString("label"),
            format = o.optString("format"),
            scale = o.optDouble("scale", 1.0).toFloat().let { if (it <= 0f) 1f else it },
        )
    }
}

/**
 * How a slot is shown, as opposed to which photograph it holds — the contract every renderer
 * implements. The defaults are the brain's own, so a plan that arrives short of a field looks the
 * same as one that carries it.
 */
data class FrameSettings(
    val engine: String = "web",
    val dwellSeconds: Float = 45f,
    val transition: String = "fade",
    val transitionSeconds: Float = 1.5f,
    val motion: String = "kenburns",
    val motionAmount: Float = 0.08f,
    val fit: String = "auto",
    val fillMaxScale: Float = 3f,
    val panMaxUpscale: Float = 1.5f,
    val panMinWidth: Float = 0.55f,
    val faceBias: String = "end",
    val faceBiasWindow: Float = 0.55f,
    val backdrop: String = "blur",
    val showSource: Boolean = true,
    val showDate: Boolean = true,
    val showPlace: Boolean = true,
    val overlayDrift: Boolean = true,
    val driftAmplitude: Float = 24f,
    val driftSeconds: Float = 240f,
    /** The closest an overlay ever comes to an edge, as a percentage of the screen's **width**. */
    val edgeMargin: Float = 2.5f,
    val widgetBackground: Float = 0f,
    val widgets: List<Widget> = emptyList(),
) {
    /** Whether one slot gives way to the next by fading rather than by cutting. */
    val fades: Boolean get() = transition != "cut" && transitionSeconds > 0f

    companion object {
        fun from(o: JSONObject): FrameSettings {
            val defaults = FrameSettings()
            return FrameSettings(
                engine = o.optString("engine", defaults.engine),
                dwellSeconds = duration(o.optString("dwell"), defaults.dwellSeconds),
                transition = o.optString("transition", defaults.transition),
                transitionSeconds =
                    duration(o.optString("transition_time"), defaults.transitionSeconds),
                motion = o.optString("motion", defaults.motion),
                motionAmount = o.optDouble("motion_amount", 0.08).toFloat(),
                fit = o.optString("fit", defaults.fit),
                fillMaxScale = o.optDouble("fill_max_scale", 3.0).toFloat(),
                panMaxUpscale = o.optDouble("pan_max_upscale", 1.5).toFloat(),
                panMinWidth = o.optDouble("pan_min_width", 0.55).toFloat(),
                // It was a boolean before it was three-valued, and settings saved by an earlier
                // build are still out there.
                faceBias = when (val given = o.opt("face_bias")) {
                    true -> "end"
                    false -> "off"
                    is String -> given
                    else -> defaults.faceBias
                },
                faceBiasWindow = o.optDouble("face_bias_window", 0.55).toFloat(),
                backdrop = o.optString("backdrop", defaults.backdrop),
                showSource = o.optBoolean("show_source", true),
                showDate = o.optBoolean("show_date", true),
                showPlace = o.optBoolean("show_place", true),
                overlayDrift = o.optBoolean("overlay_drift", true),
                driftAmplitude = o.optDouble("drift_amplitude", 24.0).toFloat(),
                driftSeconds = duration(o.optString("drift_period"), defaults.driftSeconds),
                edgeMargin = o.optDouble("edge_margin", 2.5).toFloat(),
                widgetBackground = o.optDouble("widget_background", 0.0).toFloat(),
                widgets = o.optJSONArray("widgets").map(Widget::from),
            )
        }

        /**
         * Go writes durations as it writes them in config — "45s", "1.5s", "4m0s" — so that the
         * console round-trips something a person can read rather than a count of nanoseconds. This
         * is the same reading the browser player does; see parseDuration in common.js.
         */
        fun duration(text: String?, fallback: Float): Float {
            if (text.isNullOrEmpty()) return fallback
            var total = 0f
            var seen = false
            for (m in Regex("([\\d.]+)(ns|us|ms|s|m|h)").findAll(text)) {
                val value = m.groupValues[1].toFloatOrNull() ?: continue
                total += value * (UNITS[m.groupValues[2]] ?: continue)
                seen = true
            }
            return if (seen) total else fallback
        }

        private val UNITS = mapOf(
            "ns" to 1e-9f, "us" to 1e-6f, "ms" to 1e-3f,
            "s" to 1f, "m" to 60f, "h" to 3600f,
        )
    }
}

/** A batch to play, and how to play it. */
class Plan(val slots: List<Slot>, val frame: FrameSettings) {
    companion object {
        fun from(body: JSONObject, base: String) = Plan(
            slots = body.optJSONArray("slots").map { Slot.from(it, base) },
            frame = FrameSettings.from(body.optJSONObject("frame") ?: JSONObject()),
        )
    }
}

private fun <T> JSONArray?.map(build: (JSONObject) -> T): List<T> {
    if (this == null) return emptyList()
    val out = ArrayList<T>(length())
    for (i in 0 until length()) optJSONObject(i)?.let { out.add(build(it)) }
    return out
}
