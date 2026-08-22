package io.chromatrope.tv

import android.view.View

/**
 * Something that draws the frame.
 *
 * There are two, and they are not equals. The web player — the one the brain serves, in a WebView —
 * is *the* renderer: it is complete, it is where the look is developed, and deploying the brain
 * deploys it. The native one is a **reduced fallback** for hardware that cannot carry a WebView
 * doing this. A Shield runs the web player at eighteen milliseconds a frame against a
 * sixteen-millisecond budget, which is fine to look at; a cheaper stick does not, and rather than
 * have nothing on that screen it gets the smaller renderer and a shorter list of features.
 *
 * The shell knows nothing about either beyond this. See docs/adr/0001-rendering-engine.md.
 */
interface FrameSurface {
    /** The view to put on screen. Created once, in the constructor. */
    val view: View

    /**
     * Whether the renderer is currently using the directional pad for something of its own.
     *
     * The host has to know, because Back means two different things: "stop adjusting this" while
     * something is open over the photograph, and "wake the television up" otherwise.
     */
    val interactive: Boolean

    /** Handles a key from the remote. Returns whether it was used. */
    fun handleKey(keyCode: Int): Boolean

    /** The screen is being looked at again. */
    fun resume()

    /** Somebody switched away. Stop decoding and animating behind whatever they switched to. */
    fun pause()

    /** Release everything; the surface is not used again. */
    fun destroy()
}
