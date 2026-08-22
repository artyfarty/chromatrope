package io.chromatrope.tv

import android.view.View

/**
 * Something that draws the frame.
 *
 * There are two: a WebView showing the player the brain serves, and a renderer written here. They
 * are not a fallback and a real one — they are two answers to the same question, and which is right
 * depends on the hardware. A Shield runs the web player at eighteen milliseconds a frame against a
 * sixteen-millisecond budget, which is fine to look at; a cheaper stick does not, and that is what
 * the native one is for.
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
