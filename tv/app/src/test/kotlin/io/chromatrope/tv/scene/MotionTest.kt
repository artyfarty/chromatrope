package io.chromatrope.tv.scene

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.abs
import kotlin.random.Random

/**
 * The pan is the product, so it is the thing worth testing.
 *
 * These are not tests of an implementation detail — they are the promises the look is made of, and
 * every one of them was a decision argued over in a browser first. The native renderer earns the
 * right to be an alternative by keeping them.
 */
class MotionTest {

    private val screenW = 1920
    private val screenH = 1080

    private fun photo(w: Int, h: Int, faces: List<Face> = emptyList()) =
        Photo(assetId = "a", width = w, height = h, faces = faces)

    /** A fixed coin, so a test about direction is not a test about luck. */
    private fun fixed(heads: Boolean) = object : Random() {
        override fun nextBits(bitCount: Int) = if (heads) 0 else -1
    }

    // A portrait on a landscape screen can only be seen large by being revealed over time. This is
    // the whole reason there is motion at all.
    @Test
    fun `a portrait is revealed top to bottom`() {
        val move = Motion.plan(photo(3000, 4000), FrameSettings(), screenW, screenH)
        assertTrue("a portrait should pan vertically", move.vertical)
        assertTrue("a portrait should move at all", move.moves)
        assertTrue("it has to cover the screen to be worth panning", move.scale > 1.5f)
        assertTrue("covering the screen means the backdrop has nothing to do", move.fills)
    }

    // The pan's range is the overflow itself rather than an arbitrary percentage, so the whole
    // photograph is seen exactly once.
    @Test
    fun `the travel is the overflow and no more`() {
        val move = Motion.plan(
            photo(3000, 4000), FrameSettings(faceBias = "off"), screenW, screenH, direction = 1,
        )
        val travel = (move.scale - 1f) / 2f
        assertEquals(-travel, move.from, 1e-4f)
        assertEquals(travel, move.to, 1e-4f)
    }

    // A pair travels in opposite directions. Both drifting the same way reads as one wide picture
    // sliding past; against each other it reads as two, which is what it is.
    @Test
    fun `a pair travels apart`() {
        val f = FrameSettings(faceBias = "off")
        val left = Motion.plan(photo(3000, 4000), f, screenW / 2, screenH, direction = 1)
        val right = Motion.plan(photo(3000, 4000), f, screenW / 2, screenH, direction = -1)
        assertTrue("the two should not set off the same way", left.from * right.from < 0f)
        assertEquals(left.from, right.to, 1e-4f)
    }

    // Left to itself the same photograph should not always start from the same edge.
    @Test
    fun `a lone photograph varies`() {
        val f = FrameSettings(faceBias = "off")
        val heads = Motion.plan(photo(3000, 4000), f, screenW, screenH, random = fixed(true))
        val tails = Motion.plan(photo(3000, 4000), f, screenW, screenH, random = fixed(false))
        assertEquals(heads.from, tails.to, 1e-4f)
        assertEquals(heads.to, tails.from, 1e-4f)
    }

    // Filling a 1080p television with a photograph from a 2012 telephone means showing 960 pixels
    // across 1920, and panning through that magnifies the softness rather than the picture.
    @Test
    fun `a photograph too small to fill is not blown up to fill`() {
        val old = photo(1200, 1600)
        val small = Motion.plan(old, FrameSettings(), screenW, screenH)
        assertFalse("not filling the screen means the backdrop has work to do", small.fills)

        // The cap is on how far the photograph's own pixels are stretched, which is not the same
        // number as the pan's scale: the pan scales what is already fitted into the screen. A
        // portrait shown in a narrow column may well be scaled by two and still be enlarged by
        // less than one and a half.
        val (_, drawnH) = Motion.needed(old, small, screenW, screenH)
        assertEquals(
            "enlarged ${drawnH.toFloat() / old.height} times its own pixels",
            1.5f, drawnH.toFloat() / old.height, 1e-2f,
        )
        assertTrue("it should still be panned, just in a narrower column", small.moves)

        // And one with pixels to spare still fills it: this is a question about resolution, not
        // about shape.
        assertTrue(Motion.plan(photo(3000, 4000), FrameSettings(), screenW, screenH).fills)
    }

    // A pan across a strip down the middle of the screen is fidgeting, not motion.
    @Test
    fun `a photograph far too small is held still`() {
        val move = Motion.plan(photo(320, 240), FrameSettings(), screenW, screenH)
        assertFalse("a tiny photograph should not be panned", move.moves)
        assertEquals(1f, move.scale, 1e-4f)
    }

    // Turning the cap off must mean no cap, not no motion.
    @Test
    fun `zero cap means no cap`() {
        val move = Motion.plan(
            photo(1200, 1600), FrameSettings(panMaxUpscale = 0f), screenW, screenH,
        )
        assertTrue("with the cap off, everything fills", move.fills)
        assertTrue(move.scale > 2f)
    }

    // The pan aims at the subject, and — as much as it matters — it stays there. A biased pan that
    // still travels the whole photograph spends most of the slot away from the face.
    @Test
    fun `the pan arrives on the face`() {
        val high = Face(x = 0.4f, y = 0.05f, w = 0.2f, h = 0.1f, area = 0.02f)
        val move = Motion.plan(
            photo(3000, 4000, listOf(high)), FrameSettings(faceBias = "end"), screenW, screenH,
        )
        val centre = high.y + high.h / 2
        val target = ((0.5f - centre) * move.scale)
            .coerceIn(-(move.scale - 1f) / 2f, (move.scale - 1f) / 2f)
        assertEquals("it should end on the face", target, move.to, 1e-3f)
        assertTrue("and start somewhere else", abs(move.from - move.to) > 1e-3f)

        // Opening on the face is the same journey, the other way round.
        val opening = Motion.plan(
            photo(3000, 4000, listOf(high)), FrameSettings(faceBias = "start"), screenW, screenH,
        )
        assertEquals(target, opening.from, 1e-3f)
    }

    // Biasing narrows the travel: that is the point of the window.
    @Test
    fun `a narrow bias window travels less than the whole photograph`() {
        val face = Face(x = 0.4f, y = 0.4f, w = 0.2f, h = 0.2f, area = 0.04f)
        val subject = photo(3000, 4000, listOf(face))
        val wide = Motion.plan(subject, FrameSettings(faceBiasWindow = 1f), screenW, screenH)
        val narrow = Motion.plan(subject, FrameSettings(faceBiasWindow = 0.2f), screenW, screenH)
        assertTrue(
            "a narrow window should cover less ground",
            abs(narrow.to - narrow.from) < abs(wide.to - wide.from),
        )
    }

    // A photograph already the shape of the screen would sit perfectly still without the extra.
    @Test
    fun `a photograph the shape of the screen still moves`() {
        val move = Motion.plan(photo(1920, 1080), FrameSettings(), screenW, screenH)
        assertTrue("16:9 content should still drift", move.moves)
        assertEquals(1f + 0.08f, move.scale, 1e-4f)
    }

    // Motion off means motion off, and nothing else changes about how the photograph is shown.
    @Test
    fun `motion off holds it still and still fills`() {
        val move = Motion.plan(photo(3000, 4000), FrameSettings(motion = "none"), screenW, screenH)
        assertFalse(move.moves)
        assertTrue(move.fills)
    }

    // Never crop means never crop.
    @Test
    fun `fit shows the whole photograph`() {
        val move = Motion.plan(photo(3000, 4000), FrameSettings(fit = "fit"), screenW, screenH)
        assertFalse("fitting must not scale up to cover", move.fills)
        assertTrue(move.scale <= 1f + 0.08f + 1e-4f)
    }

    // An asset the brain knows nothing about must not take the slideshow down with it.
    @Test
    fun `nonsense dimensions are simply held still`() {
        val move = Motion.plan(photo(0, 0), FrameSettings(), screenW, screenH)
        assertFalse(move.moves)
        assertEquals(1f, move.scale, 1e-4f)
        assertEquals(screenW to screenH, Motion.needed(photo(0, 0), move, screenW, screenH))
    }

    // The decode size is what stops a pan being a magnified blur: the photograph is asked for at
    // the size it will be drawn, which for a covered portrait is larger than the screen.
    @Test
    fun `a panned portrait is asked for at more than screen size`() {
        val subject = photo(3000, 4000)
        val move = Motion.plan(subject, FrameSettings(), screenW, screenH)
        val (w, h) = Motion.needed(subject, move, screenW, screenH)
        assertTrue("asked for ${w}x$h, which is no bigger than the screen", h > screenH)
        // And never more than the photograph could be drawn at, which is the fitted size times the
        // scale — the arithmetic the pan itself uses.
        assertEquals(h.toFloat(), screenH * move.scale, 1f)
    }

    // Durations arrive as Go writes them, so that the console round-trips something readable.
    @Test
    fun `go durations are read the way the browser reads them`() {
        assertEquals(45f, FrameSettings.duration("45s", 0f), 1e-4f)
        assertEquals(1.5f, FrameSettings.duration("1.5s", 0f), 1e-4f)
        assertEquals(240f, FrameSettings.duration("4m0s", 0f), 1e-4f)
        assertEquals(3661f, FrameSettings.duration("1h1m1s", 0f), 1e-4f)
        assertEquals(0.25f, FrameSettings.duration("250ms", 0f), 1e-4f)
        // Nothing readable in it means the default, not zero: a dwell of zero is not a slideshow.
        assertEquals(45f, FrameSettings.duration("", 45f), 1e-4f)
        assertEquals(45f, FrameSettings.duration("soon", 45f), 1e-4f)
    }
}
