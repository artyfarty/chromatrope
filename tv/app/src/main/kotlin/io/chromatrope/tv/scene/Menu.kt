package io.chromatrope.tv.scene

import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView

/**
 * What to do about this photograph.
 *
 * The centre key used to pause. Pausing is a thing a slideshow does; it is not a thing anybody
 * reaches for a remote to ask for. What people actually want, sitting in front of a photograph they
 * have an opinion about, is to say the opinion — so the centre key opens this instead, and pausing
 * lives in it.
 *
 * The web player also offers "never this face", which needs the detected faces drawn over the
 * photograph so choosing is looking rather than matching names. That is a picker, not a menu, and
 * it is on the other side of the line this renderer draws for now.
 */
class Menu(context: Context) : FrameLayout(context) {

    /** An item's id is also the verdict it posts, which is why "pause" is the odd one out. */
    class Item(val id: String, val label: String, val glyph: String, val hint: String)

    private val items = listOf(
        Item("like", "Like", "♥", "remembered; nothing else, for now"),
        Item("dislike", "Never again", "⊘", "off every frame in the house, immediately"),
        Item("pause", "Pause", "❙❙", "hold this photograph"),
    )

    private val panel = LinearLayout(context).apply { orientation = LinearLayout.VERTICAL }

    private var at = 0
    private var vh = 0f
    private var vw = 0f
    private var held: String = ""

    /** Whether the menu is on screen and holding the pad. */
    var open = false
        private set

    init {
        visibility = View.GONE
        addView(panel, LayoutParams(
            LayoutParams.WRAP_CONTENT, LayoutParams.WRAP_CONTENT, Gravity.CENTER,
        ))
    }

    fun open(width: Int, height: Int, verdict: String) {
        vh = height / 100f
        vw = width / 100f
        at = 0
        held = verdict
        open = true
        visibility = View.VISIBLE
        draw()
    }

    fun close() {
        open = false
        visibility = View.GONE
        panel.removeAllViews()
    }

    fun move(step: Int) {
        at = (at + step + items.size) % items.size
        draw()
    }

    fun chosen(): Item = items[at]

    private fun draw() {
        panel.background = GradientDrawable().apply {
            cornerRadius = 1.2f * vw
            setColor(Color.argb(209, 9, 9, 13))
            setStroke(1, Color.argb(26, 255, 255, 255))
        }
        panel.setPadding((1.4f * vw).toInt(), (1.6f * vh).toInt(),
            (1.4f * vw).toInt(), (1.6f * vh).toInt())
        panel.minimumWidth = (34f * vw).toInt()

        panel.removeAllViews()
        items.forEachIndexed { index, item -> panel.addView(row(item, index == at)) }
    }

    private fun row(item: Item, on: Boolean): View {
        // Pressing the same verdict again takes it back. A remote has no other way to undo, and a
        // dislike that cannot be undone is a dislike people are careful about pressing.
        val undo = held == item.id
        val row = LinearLayout(context).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding((1.2f * vw).toInt(), (1.1f * vh).toInt(),
                (1.2f * vw).toInt(), (1.1f * vh).toInt())
            if (on) {
                background = GradientDrawable().apply {
                    cornerRadius = 0.8f * vw
                    setColor(Color.argb(26, 255, 255, 255))
                    setStroke(2, ACCENT)
                }
            }
        }
        row.addView(text(item.glyph, 3.2f, Typeface.DEFAULT, if (undo) ACCENT else Color.WHITE, 0.85f)
            .apply { width = (3.4f * vh).toInt(); gravity = Gravity.CENTER })

        val words = LinearLayout(context).apply { orientation = LinearLayout.VERTICAL }
        val label = if (undo) "Undo " + item.label.lowercase() else item.label
        words.addView(text(
            label, 2.4f, Typeface.create("sans-serif-medium", Typeface.NORMAL), Color.WHITE, 1f,
        ))
        words.addView(text(item.hint, 1.5f, Typeface.DEFAULT, Color.WHITE, 0.6f))
        row.addView(words, LinearLayout.LayoutParams(
            LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT,
        ).apply { leftMargin = (1.2f * vw).toInt() })

        val params = LinearLayout.LayoutParams(
            LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT,
        ).apply { topMargin = if (panel.childCount > 0) (0.8f * vh).toInt() else 0 }
        row.layoutParams = params
        return row
    }

    private fun text(value: String, sizeVh: Float, face: Typeface, colour: Int, opacity: Float) =
        TextView(context).apply {
            text = value
            setTextColor(colour)
            alpha = opacity
            typeface = face
            includeFontPadding = false
            setTextSize(TypedValue.COMPLEX_UNIT_PX, sizeVh * vh)
        }

    private companion object {
        /** The one colour that is the same on a television and in a browser. See player.css. */
        val ACCENT = Color.rgb(0xd7, 0xa2, 0x5f)
    }
}
