package io.chromatrope.tv.scene

import kotlin.math.abs
import kotlin.math.ceil
import kotlin.random.Random

/**
 * Where a photograph starts, where it ends, and how large it is while it gets there.
 *
 * [from] and [to] are fractions of the pane's own size along [vertical]'s axis, which is how CSS
 * expresses the same thing and therefore how the browser player already does it. The renderer turns
 * them into pixels; nothing in here knows what a pixel is, which is what makes it testable.
 */
data class Move(
    val from: Float,
    val to: Float,
    val scale: Float,
    val vertical: Boolean,
    /** Whether the photograph covers the pane, and therefore whether the backdrop has work to do. */
    val fills: Boolean,
) {
    val moves: Boolean get() = abs(to - from) > 1e-4f
}

/**
 * The motion is the product, not decoration: a portrait on a landscape screen can only be seen
 * large by being revealed over time.
 *
 * A port of planMotion() in the brain's player.js, deliberately line for line. The look was
 * developed and argued over in a browser, at a fraction of what doing it on a television costs, and
 * the point of a second renderer is that it shows the same thing — so this is a translation of a
 * reference rather than a second opinion about what a pan should be. Where the two must agree, they
 * agree because this is the same arithmetic.
 *
 * The photograph is laid out fitted whole inside the pane. Scaling by the cover scale makes it
 * exactly fill; everything beyond that is overflow to travel through. Panning therefore runs along
 * whichever axis overflows — vertically for a portrait, horizontally for a 4:3 on a 16:9 screen —
 * and its range is the overflow itself rather than an arbitrary percentage.
 *
 * @param paneW the pane's width in device pixels, which for a pair is half the screen.
 * @param paneH the pane's height in device pixels.
 * @param direction which way to travel, for a pair that should not drift the same way twice; null
 *   lets the same photograph vary between showings.
 */
object Motion {

    fun plan(
        photo: Photo,
        f: FrameSettings,
        paneW: Int,
        paneH: Int,
        direction: Int? = null,
        random: Random = Random.Default,
    ): Move {
        val still = Move(0f, 0f, 1f, vertical = false, fills = false)
        if (photo.width <= 0 || photo.height <= 0 || paneW <= 0 || paneH <= 0) return still

        val frameAspect = paneW.toFloat() / paneH
        val imgAspect = photo.width.toFloat() / photo.height
        val coverScale =
            if (imgAspect > frameAspect) imgAspect / frameAspect else frameAspect / imgAspect

        var wantsFill = f.fit == "fill" ||
            (f.fit == "auto" && coverScale <= (if (f.fillMaxScale > 0) f.fillMaxScale else 3f))
        // A little beyond cover, so a photograph already the shape of the screen still has somewhere
        // to drift. Without it, 16:9 content would sit perfectly still.
        val extra = if (f.motion == "kenburns") f.motionAmount else 0f
        var scale = if (wantsFill) coverScale + extra else 1f + extra

        // What the photograph's own pixels can support.
        //
        // Filling a 1080p television with a portrait taken on a 2012 telephone means showing 960
        // pixels across 1920, and panning through that magnifies the softness rather than the
        // picture. Above the cap it is shown in a narrower column — still panned, still moving, but
        // at a scale it can resolve; below a useful column width it is shown whole and held still,
        // because a pan across a strip down the middle of the screen is fidgeting, not motion.
        if (f.panMaxUpscale > 0) {
            val fitted = if (imgAspect > frameAspect) {
                paneW.toFloat() / photo.width
            } else {
                paneH.toFloat() / photo.height
            }
            val room = f.panMaxUpscale / fitted
            if (room < scale) {
                if (room <= 1f || room / scale < f.panMinWidth) {
                    return Move(0f, 0f, 1f, vertical = false, fills = false)
                }
                scale = room
                // It no longer reaches the edges, so the backdrop has work to do again.
                wantsFill = false
            }
        }

        if (f.motion != "kenburns" || scale <= 1.001f) {
            return Move(0f, 0f, scale, vertical = false, fills = wantsFill)
        }

        // The travel is half the overflow each way: the pane is the box the offset is a fraction of,
        // and the photograph is scale times its size.
        val travel = (scale - 1f) / 2f
        val vertical = imgAspect < frameAspect

        var a = -travel
        var b = travel
        // No fixed direction; the same photograph should vary. Unless a caller has an opinion — a
        // pair of portraits travels in opposite directions, which is the whole charm of showing two.
        val flip = if (direction == null) random.nextBoolean() else direction < 0
        if (flip) {
            a = travel
            b = -travel
        }

        // Face bias aims the move at the subject. The face position is a fraction of the photograph
        // and the visible window is 1/scale of it, so the offset that centres the face is its
        // distance from the middle, scaled into the pane's own units.
        //
        // The window matters as much as the endpoint: a biased pan that still travels the whole
        // photograph spends most of the slot away from the subject, which defeats the point.
        if (f.faceBias != "off" && photo.faces.isNotEmpty()) {
            val biggest = photo.faces.maxByOrNull { it.area }!!
            val centre = if (vertical) biggest.y + biggest.h / 2 else biggest.x + biggest.w / 2
            val target = ((0.5f - centre) * scale).coerceIn(-travel, travel)

            val span = travel * f.faceBiasWindow
            val before = (target - span).coerceIn(-travel, travel)
            val after = (target + span).coerceIn(-travel, travel)
            // Whichever side has more room, so a face near an edge still gets a visible move.
            val other = if (abs(before - target) >= abs(after - target)) before else after

            if (f.faceBias == "start") {
                a = target
                b = other
            } else {
                a = other
                b = target
            }
        }

        return Move(a, b, scale, vertical, wantsFill)
    }

    /**
     * How large a photograph will actually be drawn: the size it is fitted to inside the pane,
     * multiplied by whatever the pan scales it up to.
     *
     * This is what decides how many pixels to decode, and it is not the size of the screen. A
     * portrait filling a 1080p television is enlarged two and a half times, and a bitmap decoded to
     * fit the screen would be panned through as a magnified blur.
     */
    fun needed(photo: Photo, move: Move, paneW: Int, paneH: Int): Pair<Int, Int> {
        if (photo.width <= 0 || photo.height <= 0 || paneW <= 0 || paneH <= 0) return paneW to paneH
        val imgAspect = photo.width.toFloat() / photo.height
        val paneAspect = paneW.toFloat() / paneH
        val fitW: Float
        val fitH: Float
        if (imgAspect > paneAspect) {
            fitW = paneW.toFloat()
            fitH = paneW / imgAspect
        } else {
            fitH = paneH.toFloat()
            fitW = paneH * imgAspect
        }
        return ceil(fitW * move.scale).toInt() to ceil(fitH * move.scale).toInt()
    }
}
