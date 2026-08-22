package io.chromatrope.tv.scene

import android.animation.Animator
import android.animation.ObjectAnimator
import android.content.Context
import android.graphics.Bitmap
import android.graphics.Color
import android.graphics.PorterDuff
import android.view.View
import android.view.animation.LinearInterpolator
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout

/**
 * One turn of the slideshow, drawn.
 *
 * A slot is a row of panes whether it holds one photograph or two, so nothing below here has to
 * know which: a pair is not a special case of a slot, it is a slot with two panes in it. The two
 * travel in opposite directions — both drifting the same way reads as one wide picture sliding
 * past, and against each other it reads as two, which is what it is.
 */
class SlotView(context: Context, private val images: Images) : FrameLayout(context) {

    private val row = LinearLayout(context).apply { orientation = LinearLayout.HORIZONTAL }
    private val handles = ArrayList<Images.Handle>()
    private val animators = ArrayList<Animator>()

    init {
        setBackgroundColor(Color.BLACK)
        addView(row, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
    }

    fun show(slot: Slot, f: FrameSettings, width: Int, height: Int) {
        release()

        val panes = slot.panes
        val gap = if (panes.size > 1) (0.005f * width).toInt() else 0
        val paneW = (width - gap * (panes.size - 1)) / panes.size

        panes.forEachIndexed { index, photo ->
            // A pair is asked to travel in opposite directions; a lone photograph varies by itself.
            val direction = if (panes.size > 1) (if (index == 0) 1 else -1) else null
            val move = Motion.plan(photo, f, paneW, height, direction)
            val pane = pane(photo, f, move, paneW, height)
            row.addView(pane, LinearLayout.LayoutParams(paneW, height).apply {
                if (index > 0) leftMargin = gap
            })
        }
    }

    private fun pane(photo: Photo, f: FrameSettings, move: Move, w: Int, h: Int): View {
        val pane = FrameLayout(context).apply {
            // Each pane clips its own photograph. Without this a pair overlaps in the middle the
            // moment either of them is scaled past its share of the screen.
            clipChildren = true
        }

        // The backdrop fills what the photograph does not cover: the photograph itself, enlarged
        // past all detail, so the edges of a narrow column are the picture's own colours rather
        // than a black band.
        if (f.backdrop == "blur" && !move.fills) {
            val backdrop = ImageView(context).apply {
                scaleType = ImageView.ScaleType.CENTER_CROP
                setColorFilter(Color.rgb(115, 115, 115), PorterDuff.Mode.MULTIPLY)
                scaleX = 1.15f
                scaleY = 1.15f
            }
            pane.addView(backdrop, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
            blurred(photo.thumbnail, 12) { backdrop.setImageBitmap(it) }
        }

        // Stands in until the full-size photograph arrives: the same picture at thumbnail size,
        // blurred, so its lack of detail reads as depth of field rather than as a failure.
        val standIn = ImageView(context).apply {
            scaleType = ImageView.ScaleType.FIT_CENTER
            place(this, move, w, h, move.from)
        }
        pane.addView(standIn, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        blurred(photo.thumbnail, 44) { standIn.setImageBitmap(it) }

        val image = ImageView(context).apply {
            scaleType = ImageView.ScaleType.FIT_CENTER
            alpha = 0f
            place(this, move, w, h, move.from)
        }
        pane.addView(image, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))

        // The pan starts now, whether or not the bytes have arrived. A photograph that took four
        // seconds to fetch is four seconds into its slot, and starting its travel from the top then
        // would leave it still moving after the next one had begun.
        if (move.moves) {
            val axis = if (move.vertical) View.TRANSLATION_Y else View.TRANSLATION_X
            val span = if (move.vertical) h else w
            val animator = ObjectAnimator.ofFloat(
                image, axis, move.from * span, move.to * span,
            ).apply {
                duration = ((f.dwellSeconds + f.transitionSeconds) * 1000).toLong()
                interpolator = LinearInterpolator()
                start()
            }
            animators.add(animator)
        }

        val (needW, needH) = Motion.needed(photo, move, w, h)
        handles.add(images.load(photo.preview, needW, needH) { bitmap ->
            if (bitmap == null) return@load
            image.setImageBitmap(bitmap)
            image.animate().alpha(1f).setDuration(450).start()
            standIn.animate().alpha(0f).setStartDelay(450).setDuration(200).start()
        })

        return pane
    }

    private fun place(view: View, move: Move, w: Int, h: Int, at: Float) {
        view.pivotX = w / 2f
        view.pivotY = h / 2f
        view.scaleX = move.scale
        view.scaleY = move.scale
        if (move.vertical) view.translationY = at * h else view.translationX = at * w
    }

    /**
     * A blur, done by throwing the pixels away and letting the hardware put them back.
     *
     * There is no cheap Gaussian on this platform below API 31, and there does not need to be: an
     * image reduced to a few dozen pixels and stretched over a television is bilinear
     * interpolation, which is what a heavy blur looks like anyway. It costs one small allocation
     * and no per-frame work at all.
     */
    private fun blurred(url: String, longEdge: Int, onDone: (Bitmap) -> Unit) {
        handles.add(images.load(url, longEdge, longEdge) { bitmap ->
            if (bitmap == null || bitmap.width <= 0 || bitmap.height <= 0) return@load
            val scale = longEdge.toFloat() / maxOf(bitmap.width, bitmap.height)
            val small = if (scale >= 1f) bitmap else Bitmap.createScaledBitmap(
                bitmap,
                (bitmap.width * scale).toInt().coerceAtLeast(1),
                (bitmap.height * scale).toInt().coerceAtLeast(1),
                true,
            )
            onDone(small)
        })
    }

    /** Frees everything this slot was holding. An invisible full-screen photograph still costs. */
    fun release() {
        handles.forEach { it.cancel() }
        handles.clear()
        animators.forEach { it.cancel() }
        animators.clear()
        for (i in 0 until row.childCount) {
            val pane = row.getChildAt(i) as? FrameLayout ?: continue
            for (j in 0 until pane.childCount) {
                (pane.getChildAt(j) as? ImageView)?.apply {
                    animate().cancel()
                    setImageDrawable(null)
                }
            }
        }
        row.removeAllViews()
    }
}
