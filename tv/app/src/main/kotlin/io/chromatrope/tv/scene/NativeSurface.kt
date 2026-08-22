package io.chromatrope.tv.scene

import android.content.Context
import android.graphics.Color
import android.os.Handler
import android.os.Looper
import android.util.Log
import android.view.KeyEvent
import android.view.View
import android.widget.FrameLayout
import io.chromatrope.tv.Config
import io.chromatrope.tv.FrameSurface
import io.chromatrope.tv.R

/**
 * The fallback renderer: the scene drawn by this application rather than by a WebView.
 *
 * Not the destination and not an improvement — the web player is the renderer, and this is what a
 * screen gets when it cannot run one. The web player is measured at eighteen milliseconds a frame
 * on a Shield against a sixteen-millisecond budget, which is fine to look at on that hardware and is
 * not available at all on cheaper sticks. See docs/adr/0001-rendering-engine.md.
 *
 * So it is deliberately, permanently the smaller one. No Home Assistant tiles, no Grafana panels, no
 * filmstrip and no face picker: those are most of the weight and all of the difficulty, and a second
 * complete renderer would cost twice to build and twice to change forever after. What it does draw —
 * the pan, the pair, the backdrop, the caption — is the same arithmetic the browser player uses, so
 * a screen that has fallen back still looks like the others rather than like a different product.
 *
 * @param onEngine what the brain says should be drawing this frame, reported as soon as a plan or a
 *   settings change says so. This renderer cannot become the other one; its host can.
 */
class NativeSurface(
    context: Context,
    private val onEngine: (String) -> Unit,
) : FrameLayout(context), FrameSurface {

    private val main = Handler(Looper.getMainLooper())
    private val images = Images(context, { Config.token(context) })
    private val brain = Brain(context, Config.baseUrl(context), { Config.token(context) })

    // Two of everything, so one photograph can fade into the next.
    private val layers = listOf(SlotView(context, images), SlotView(context, images))
    private val overlay = Overlay(context)
    private val menu = Menu(context)
    private val pairing = Pairing(context)

    private var slots: List<Slot> = emptyList()
    private var index = -1
    private var layer = 0
    private var settings: FrameSettings? = null
    private var current: Slot? = null

    private var paused = false
    private var running = false
    private var started = false
    private var generation = 0

    /** Until when to ignore a re-plan announcement, because this screen caused it. */
    private var ignoreSelection = 0L

    private val advance = Runnable { next(1) }
    private val retry = Runnable { load() }
    private val closeMenu = Runnable { menu.close() }
    private val tick = object : Runnable {
        override fun run() {
            // The overlays are redrawn on a clock of their own. Rebuilding them only when the
            // photograph changes leaves a clock that can be most of a minute wrong, which is worse
            // than having no clock.
            if (running) overlay.show(current)
            main.postDelayed(this, 10_000)
        }
    }

    override val view: View get() = this
    override val interactive: Boolean get() = menu.open

    init {
        setBackgroundColor(Color.BLACK)
        val fill = LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT)
        for (l in layers) {
            l.alpha = 0f
            addView(l, fill)
        }
        addView(overlay, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        addView(menu, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        addView(pairing, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        // Nothing can be planned before the screen has a size: whether one photograph can fill it
        // is a question about a particular screen, and the brain is told which one this is.
        if (w > 0 && h > 0 && !started) {
            started = true
            load()
            brain.listen(::onBrainEvent)
        }
    }

    // ---- the batch ---------------------------------------------------------

    private fun load() {
        main.removeCallbacks(retry)
        brain.plan(width, height, BATCH) { reply ->
            if (reply.refused) {
                // Not paired, or thrown out. A television is not somewhere anybody can type a
                // token, so it asks for a code and puts it on the wall.
                askToBePaired()
                return@plan
            }
            val plan = reply.value
            if (plan == null) {
                // The brain is on a server that gets rebooted, and there was nothing on disk to
                // fall back to either. Try again rather than paint an error on a wall.
                Log.i(TAG, "no plan; retrying")
                main.postDelayed(retry, 15_000)
                return@plan
            }
            pairing.hide()
            apply(plan.frame)
            slots = plan.slots
            index = -1
            next(1)
        }
    }

    // ---- being let in ------------------------------------------------------

    private fun askToBePaired() {
        main.removeCallbacks(advance)
        for (l in layers) {
            l.release()
            l.alpha = 0f
        }
        overlay.show(null)
        pairing.waiting(context.getString(R.string.pair_asking))

        brain.requestPairing(Config.deviceName(context)) { asked ->
            if (asked == null) {
                pairing.waiting(context.getString(R.string.pair_unreachable))
                main.postDelayed(retry, 15_000)
                return@requestPairing
            }
            pairing.show(asked.code, Config.baseUrl(context), width, height)
            pollPairing(asked, System.currentTimeMillis() + asked.lifeMs)
        }
    }

    private fun pollPairing(asked: Brain.Request, until: Long) {
        main.postDelayed({
            if (!running) return@postDelayed
            if (System.currentTimeMillis() > until) {
                // The code went stale sitting on a wall nobody walked past. Ask for another.
                askToBePaired()
                return@postDelayed
            }
            brain.collectPairing(asked.deviceCode) { reply ->
                when {
                    reply.refused -> askToBePaired()
                    reply.value != null -> {
                        Config.setToken(context, reply.value)
                        pairing.hide()
                        load()
                    }
                    else -> pollPairing(asked, until)
                }
            }
        }, asked.intervalMs)
    }

    private fun apply(f: FrameSettings) {
        settings = f
        // The brain may want the other renderer entirely. Reported every time, because a screen
        // nobody is standing in front of has no other way to find out.
        onEngine(f.engine)
        overlay.apply(f, width, height)
        overlay.show(current)
    }

    private fun onBrainEvent(name: String) {
        when (name) {
            // Presentation changed. Apply it to the photograph already on screen.
            // The stream also opens with a hello, which is how a restarted brain gets a chance to
            // say it has changed its mind about the renderer.
            "frame", "hello" -> brain.frameSettings { it?.let(::apply) }
            // Which photographs are eligible has changed, so the batch in hand was chosen under
            // rules that no longer apply — unless this screen is what changed them.
            "selection" -> if (System.currentTimeMillis() >= ignoreSelection) load()
        }
    }

    private fun next(step: Int) {
        main.removeCallbacks(advance)
        if (slots.isEmpty()) return
        // Reaching the end of a batch on a screen that runs for hours means asking for more, not
        // replaying the same forty photographs.
        if (step > 0 && index + step >= slots.size) {
            load()
            return
        }
        index = (index + step + slots.size) % slots.size
        val slot = slots[index]
        render(slot)

        // History records what was displayed, not what was planned. Both halves of a pair are
        // reported: both were on the wall.
        for (photo in slot.panes) brain.shown(photo.assetId, slot.source)
        arm()
    }

    private fun render(slot: Slot) {
        val f = settings ?: return
        val incoming = layers[layer]
        val outgoing = layers[layer xor 1]
        layer = layer xor 1

        current = slot
        incoming.show(slot, f, width, height)
        overlay.show(slot)

        bringChildToFront(incoming)
        bringChildToFront(overlay)
        bringChildToFront(menu)

        val fade = if (f.fades && outgoing.alpha > 0f) (f.transitionSeconds * 1000).toLong() else 0L
        incoming.animate().cancel()
        incoming.alpha = if (fade > 0L) 0f else 1f
        if (fade > 0L) incoming.animate().alpha(1f).setDuration(fade).start()

        // The outgoing layer holds still underneath rather than fading out with it. Two layers
        // crossing at half opacity each show three-quarters of a photograph and a quarter of the
        // black behind them, which reads as a dip in the middle of every transition.
        //
        // The generation is what stops a fast hand on the remote retiring a layer that has since
        // become the one on screen: three presses inside one fade, and the third render's incoming
        // layer is the first render's outgoing one.
        generation++
        val mine = generation
        main.postDelayed({
            if (mine != generation) return@postDelayed
            outgoing.alpha = 0f
            // An invisible full-screen photograph is still a texture the compositor carries, and on
            // a television that is a third of the frame budget spent on something nobody can see.
            outgoing.release()
        }, fade + 100)

        prefetch()
    }

    private fun arm() {
        main.removeCallbacks(advance)
        val f = settings ?: return
        if (!paused) main.postDelayed(advance, (f.dwellSeconds * 1000).toLong())
    }

    /** Keeps the next photograph warm, so a cross-fade never waits on the network. */
    private fun prefetch() {
        val f = settings ?: return
        val upcoming = slots.getOrNull(index + 1) ?: return
        val panes = upcoming.panes
        val paneW = width / panes.size
        for (photo in panes) {
            val move = Motion.plan(photo, f, paneW, height)
            val (w, h) = Motion.needed(photo, move, paneW, height)
            images.prefetch(photo.preview, w, h)
            images.prefetch(photo.thumbnail, 44, 44)
        }
    }

    // ---- the remote --------------------------------------------------------

    override fun handleKey(keyCode: Int): Boolean {
        if (menu.open) return menuKey(keyCode)
        return when (keyCode) {
            KeyEvent.KEYCODE_DPAD_RIGHT, KeyEvent.KEYCODE_MEDIA_NEXT -> {
                next(1); true
            }
            KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_MEDIA_PREVIOUS -> {
                next(-1); true
            }
            KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_ENTER,
            KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE -> {
                openMenu(); true
            }
            // Up and down belong to the widgets and the filmstrip, which this renderer does not
            // draw. Swallowed rather than passed on: on a screensaver an unused key ends the dream,
            // and a stray press on a photo frame should not put the television back on its home
            // screen.
            KeyEvent.KEYCODE_DPAD_UP, KeyEvent.KEYCODE_DPAD_DOWN -> true
            else -> false
        }
    }

    private fun menuKey(keyCode: Int): Boolean {
        nudge()
        when (keyCode) {
            KeyEvent.KEYCODE_DPAD_UP -> menu.move(-1)
            KeyEvent.KEYCODE_DPAD_DOWN -> menu.move(1)
            KeyEvent.KEYCODE_BACK -> menu.close()
            KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_ENTER -> choose()
        }
        return true
    }

    private fun openMenu() {
        val slot = current ?: return
        menu.open(width, height, slot.verdict)
        nudge()
    }

    /** Walking away is how this ends most of the time: nobody presses Back on a photo frame. */
    private fun nudge() {
        main.removeCallbacks(closeMenu)
        main.postDelayed(closeMenu, 12_000)
    }

    private fun choose() {
        val slot = current ?: return
        val item = menu.chosen()
        main.removeCallbacks(closeMenu)
        menu.close()

        if (item.id == "pause") {
            paused = !paused
            if (paused) main.removeCallbacks(advance) else arm()
            return
        }

        // Saying the same thing twice takes it back.
        val again = slot.verdict == item.id
        val verdict = if (again) "none" else item.id
        slot.verdict = if (again) "" else item.id
        brain.verdict(slot.photo.assetId, verdict)

        // A photograph just thrown out should not still be on the wall while the frame congratulates
        // itself. A like has no reason to disturb anything.
        //
        // The brain also tells every screen to re-plan, and this screen has to ignore its own echo:
        // obeying it would move twice — once to the next photograph and again to the first of a new
        // batch a moment later, which is the flicker of a picture nobody chose.
        if (verdict == "dislike") {
            ignoreSelection = System.currentTimeMillis() + 5_000
            next(1)
        }
    }

    // ---- lifecycle ---------------------------------------------------------

    override fun resume() {
        running = true
        main.removeCallbacks(tick)
        main.post(tick)
        // Whatever was on screen went away with the window; start its turn again rather than
        // leaving a photograph that has finished its pan sitting there for the rest of its dwell.
        if (slots.isNotEmpty() && index >= 0) {
            render(slots[index])
            arm()
        }
    }

    override fun pause() {
        running = false
        main.removeCallbacks(tick)
        main.removeCallbacks(advance)
        main.removeCallbacks(closeMenu)
        menu.close()
        for (l in layers) l.release()
    }

    override fun destroy() {
        pause()
        main.removeCallbacks(retry)
        brain.shutdown()
        images.shutdown()
        removeAllViews()
    }

    private companion object {
        const val TAG = "chromatrope"

        /**
         * How many slots to ask for. Large enough that a brain that goes away mid-evening is not
         * noticed, small enough that the plan is still recent when the last of it is reached.
         */
        const val BATCH = 40
    }
}
