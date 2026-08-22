package io.chromatrope.tv.scene

import android.animation.ObjectAnimator
import android.animation.PropertyValuesHolder
import android.animation.ValueAnimator
import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView
import android.view.animation.LinearInterpolator
import java.text.DateFormat
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * What is drawn over the photograph: the caption, the clock, the date.
 *
 * Not the Home Assistant tiles and not the Grafana panels. Those are most of the weight and all of
 * the difficulty in the web player — a value system, a live stream of entity states, an interactive
 * mode with a focus ring — and this renderer exists to be the small one. The brain says which types
 * it leaves out (config.EngineOmits) and the console says so where somebody is placing them, so a
 * missing tile is a stated limitation rather than a mystery.
 *
 * Sizes are the browser player's, converted once: the stylesheet writes them in vh and vw, which
 * are hundredths of the screen, and so are these. That is what makes the two renderers look like
 * each other rather than like two people's idea of a caption.
 */
class Overlay(context: Context) : FrameLayout(context) {

    /**
     * Each corner carries the direction its own edges lie in, so the burn-in drift can move every
     * corner towards its edges together and away together rather than sliding them all one way.
     */
    private class Corner(val name: String, val sx: Int, val sy: Int, val view: LinearLayout) {
        var drift: ObjectAnimator? = null
    }

    private val corners: List<Corner>

    private var vh = 0f
    private var vw = 0f
    private var settings: FrameSettings? = null

    init {
        isFocusable = false
        corners = listOf(
            build("top-left", 1, 1, Gravity.TOP or Gravity.START),
            build("top-right", -1, 1, Gravity.TOP or Gravity.END),
            build("bottom-left", 1, -1, Gravity.BOTTOM or Gravity.START),
            build("bottom-right", -1, -1, Gravity.BOTTOM or Gravity.END),
        )
    }

    private fun build(name: String, sx: Int, sy: Int, gravity: Int): Corner {
        val column = LinearLayout(context).apply {
            orientation = LinearLayout.VERTICAL
            // A corner keeps its own alignment: text in the right-hand corners is set right, which
            // is the only way two stacked widgets read as a column rather than as a ragged edge.
            this.gravity = if (gravity and Gravity.END == Gravity.END) Gravity.END else Gravity.START
        }
        addView(column, LayoutParams(
            LayoutParams.WRAP_CONTENT, LayoutParams.WRAP_CONTENT, gravity,
        ))
        return Corner(name, sx, sy, column)
    }

    /**
     * Applies everything about where the overlays sit, as opposed to what they say.
     *
     * The margin is one number in one unit, and that unit is horizontal for both axes. A margin of
     * 3.5 % of the width at the sides and 3.5 % of the *height* at the top look like the same
     * margin written twice and are not: on a 16:9 screen that is 67 pixels against 38. Nobody
     * notices in a browser window; across a room the clock reads as jammed against the top edge.
     */
    fun apply(f: FrameSettings, width: Int, height: Int) {
        settings = f
        vh = height / 100f
        vw = width / 100f

        val inset = (f.edgeMargin * vw).toInt()
        setPadding(inset, inset, inset, inset)

        val amplitude = if (f.overlayDrift) f.driftAmplitude else 0f
        for (corner in corners) drift(corner, amplitude, f.driftSeconds)
    }

    /**
     * Burn-in protection: the overlays wander a few pixels, far too slowly to notice.
     *
     * The path runs from where the overlay was placed to the amplitude further **in**, and never
     * the other way. It used to straddle the margin, which quietly made the setting mean something
     * nobody would guess — at the defaults the clock came within 24 pixels of the edge while the
     * setting said 48. A margin that is sometimes half of what it says is not a margin.
     *
     * It rides on the corners, which persist, rather than on the widgets, which are rebuilt
     * whenever the clock changes: an animation restarted every ten seconds would never leave the
     * first pixel of its own path, which is the one thing this must not do.
     */
    private fun drift(corner: Corner, amplitude: Float, seconds: Float) {
        corner.drift?.cancel()
        corner.drift = null
        corner.view.translationX = 0f
        corner.view.translationY = 0f
        if (amplitude <= 0f) return

        corner.drift = ObjectAnimator.ofPropertyValuesHolder(
            corner.view,
            PropertyValuesHolder.ofFloat(View.TRANSLATION_X, 0f, corner.sx * amplitude),
            PropertyValuesHolder.ofFloat(View.TRANSLATION_Y, 0f, corner.sy * amplitude),
        ).apply {
            // Half the period, because the path is a there-and-back rather than a loop: one circuit
            // of it should take the wall-clock time the setting says.
            duration = (seconds * 500).toLong().coerceAtLeast(1_000)
            interpolator = LinearInterpolator()
            repeatMode = ValueAnimator.REVERSE
            repeatCount = ValueAnimator.INFINITE
            start()
        }
    }

    /** Redraws the contents of every corner for the photograph on screen. */
    fun show(slot: Slot?) {
        val f = settings ?: return
        for (corner in corners) {
            corner.view.removeAllViews()
            val here = f.widgets.filter { it.slot == corner.name }
            // The bottom corners stack away from their corner, so the first widget stays nearest it
            // either way. Reversing the list is the same thing the stylesheet does with
            // column-reverse, and rather easier to read.
            val order = if (corner.sy < 0) here.asReversed() else here
            for (widget in order) {
                val view = render(widget, slot, f, corner.view.gravity) ?: continue
                corner.view.addView(view, LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                ).apply { topMargin = if (corner.view.childCount > 0) (1.4f * vh).toInt() else 0 })
            }
        }
    }

    private fun render(w: Widget, slot: Slot?, f: FrameSettings, align: Int): View? = when (w.type) {
        "caption" -> caption(w, slot, f, align)
        "clock" -> readout(
            w, clock(w), 4.2f, Typeface.create("sans-serif-light", Typeface.NORMAL), align,
        )
        "date" -> readout(w, date(w), 2.4f, Typeface.DEFAULT, align)
        // Everything else belongs to the renderer this one is not. Drawing an empty rectangle where
        // a thermostat should be would be worse than the honest absence.
        else -> null
    }

    private fun caption(w: Widget, slot: Slot?, f: FrameSettings, align: Int): View? {
        if (slot == null) return null
        val place = listOf(slot.city, slot.country).filter { it.isNotEmpty() }.joinToString(", ")
        // A pair from two different days is two photographs, not one with a date. Saying only the
        // first would quietly attribute the second to a day it has nothing to do with.
        val when_ = slot.panes.map { day(it.takenAt) }.filter { it.isNotEmpty() }
            .distinct().joinToString(" / ")
        val sub = listOf(
            if (f.showDate) when_ else "",
            if (f.showPlace) place else "",
        ).filter { it.isNotEmpty() }.joinToString(" · ")

        if ((!f.showSource || slot.source.isEmpty()) && sub.isEmpty()) return null

        val box = box(w, align)
        if (f.showSource && slot.source.isNotEmpty()) {
            box.addView(text(
                slot.source, 2.1f * w.scale,
                Typeface.create("sans-serif-medium", Typeface.NORMAL), 1f, align,
            ))
        }
        if (sub.isNotEmpty()) {
            box.addView(
                text(sub, 1.6f * w.scale, Typeface.DEFAULT, 0.78f, align),
                LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                ).apply { topMargin = (0.3f * vh).toInt() },
            )
        }
        return box
    }

    private fun readout(w: Widget, value: String, size: Float, face: Typeface, align: Int): View {
        val box = box(w, align)
        box.addView(text(value, size * w.scale, face, 1f, align))
        if (w.label.isNotEmpty()) {
            box.addView(text(w.label, 1.5f * w.scale, Typeface.DEFAULT, 0.7f, align))
        }
        return box
    }

    /**
     * One widget's container, with the panel behind it if there is one.
     *
     * The panel is one setting for all of them and it is nothing by default: a photo frame's job is
     * the photograph, and a rectangle over it is a thing to reach for when a particular wall needs
     * it rather than the starting point. The padding comes with the panel — padding nobody can see
     * only pushes the text off its margin.
     */
    private fun box(w: Widget, align: Int): LinearLayout {
        val f = settings
        return LinearLayout(context).apply {
            orientation = LinearLayout.VERTICAL
            gravity = align
            if (f != null && f.widgetBackground > 0f) {
                background = GradientDrawable().apply {
                    cornerRadius = 0.7f * vw
                    setColor(Color.argb((f.widgetBackground * 255).toInt(), 9, 9, 13))
                    setStroke(1, Color.argb(18, 255, 255, 255))
                }
                setPadding((1.2f * vw).toInt(), (0.9f * vh).toInt(),
                    (1.2f * vw).toInt(), (0.9f * vh).toInt())
            }
        }
    }

    private fun text(value: String, sizeVh: Float, face: Typeface, opacity: Float, align: Int) =
        TextView(context).apply {
            text = value
            setTextColor(Color.WHITE)
            alpha = opacity
            typeface = face
            gravity = align
            setTextSize(TypedValue.COMPLEX_UNIT_PX, sizeVh * vh)
            includeFontPadding = false
            // The glow that makes white text legible over a photograph nobody chose. Without it a
            // caption over a bright sky is not dimmer, it is gone.
            setShadowLayer(8f, 0f, 2f, Color.argb(230, 0, 0, 0))
        }

    private fun clock(w: Widget): String {
        val pattern = if (w.format == "12h") "h:mm a" else "HH:mm"
        return SimpleDateFormat(pattern, Locale.getDefault()).format(Date())
    }

    private fun date(w: Widget): String {
        val pattern = if (w.format == "long") "EEEE d MMMM" else "EEE d MMM"
        return SimpleDateFormat(pattern, Locale.getDefault()).format(Date())
    }

    /**
     * The day a photograph was taken.
     *
     * Read straight off the front of the timestamp rather than through a time zone. The brain sends
     * the moment with the offset it was taken at, and converting that into the television's zone is
     * how a photograph taken at eleven at night on holiday acquires the following morning's date.
     */
    private fun day(iso: String): String {
        if (iso.length < 10) return ""
        val parsed = runCatching {
            SimpleDateFormat("yyyy-MM-dd", Locale.US).parse(iso.substring(0, 10))
        }.getOrNull() ?: return ""
        return DateFormat.getDateInstance(DateFormat.LONG, Locale.getDefault()).format(parsed)
    }
}
