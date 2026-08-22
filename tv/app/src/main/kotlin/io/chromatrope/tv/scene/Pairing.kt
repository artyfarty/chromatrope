package io.chromatrope.tv.scene

import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView

/**
 * A screen that has not been let in yet.
 *
 * A television cannot be typed into and a screen cannot let itself in, so it shows a short code
 * and somebody who is already trusted matches that code in the console. Everything a person needs
 * while standing in a room with a remote in their hand and no keyboard: the code, and where to
 * take it.
 */
class Pairing(context: Context) : FrameLayout(context) {

    private val what = text(2.2f, Typeface.DEFAULT, 0.6f)
    private val code = text(11f, Typeface.create("monospace", Typeface.BOLD), 1f).apply {
        setTextColor(ACCENT)
        // Read a character at a time rather than as a word, so it is tracked wide.
        letterSpacing = 0.12f
    }
    private val how = text(2.4f, Typeface.DEFAULT, 0.85f)

    private var vh = 0f

    init {
        setBackgroundColor(BACKDROP)
        visibility = View.GONE
        val column = LinearLayout(context).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER_HORIZONTAL
            addView(what)
            addView(code)
            addView(how)
        }
        addView(column, LayoutParams(
            LayoutParams.WRAP_CONTENT, LayoutParams.WRAP_CONTENT, Gravity.CENTER,
        ))
    }

    /** Puts a code on the wall. [where] is the address somebody has to open to approve it. */
    fun show(pairingCode: String, where: String, width: Int, height: Int) {
        vh = height / 100f
        resize()
        what.text = context.getString(io.chromatrope.tv.R.string.pair_what)
        code.text = pairingCode
        how.text = context.getString(io.chromatrope.tv.R.string.pair_how, where)
        (code.layoutParams as? LinearLayout.LayoutParams)?.setMargins(0, (2.5f * vh).toInt(), 0,
            (3f * vh).toInt())
        visibility = View.VISIBLE
    }

    fun hide() {
        visibility = View.GONE
    }

    /** Says what it is doing while nothing is on the wall — a blank screen explains nothing. */
    fun waiting(message: String) {
        what.text = message
        code.text = ""
        how.text = ""
        visibility = View.VISIBLE
    }

    private fun resize() {
        for ((view, size) in listOf(what to 2.2f, code to 11f, how to 2.4f)) {
            view.setTextSize(TypedValue.COMPLEX_UNIT_PX, size * vh)
        }
        how.maxWidth = (width * 0.6f).toInt()
    }

    private fun text(sizeVh: Float, face: Typeface, opacity: Float) = TextView(context).apply {
        setTextColor(Color.WHITE)
        alpha = opacity
        typeface = face
        gravity = Gravity.CENTER
        includeFontPadding = false
        setLineSpacing(0f, 1.4f)
    }

    private companion object {
        val ACCENT = Color.rgb(0xd7, 0xa2, 0x5f)

        /** Not pure black: the same field the mark is lit against. See values/colors.xml. */
        val BACKDROP = Color.rgb(0x0d, 0x0c, 0x12)
    }
}
