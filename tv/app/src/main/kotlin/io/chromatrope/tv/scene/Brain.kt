package io.chromatrope.tv.scene

import android.content.Context
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.util.Log
import org.json.JSONObject
import java.io.BufferedReader
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.Executors

/**
 * Everything this client says to the brain, and everything it hears back.
 *
 * The whole surface is four requests and a stream. There is no Immich here, no Home Assistant, no
 * credentials of any kind: a television in a living room talks to one host and nothing else, which
 * is what lets it be treated as untrusted.
 */
class Brain(context: Context, private val base: String, private val device: String) {

    private val main = Handler(Looper.getMainLooper())
    private val pool = Executors.newFixedThreadPool(2) { r ->
        Thread(r, "chromatrope-brain").apply { isDaemon = true }
    }

    /**
     * The last plan that arrived, kept so a cold start with no brain is still a slideshow.
     *
     * The photographs themselves are already on disk — see [Images] — so this is the only other
     * thing standing between a rebooted NAS and a black screen.
     */
    private val lastPlan = File(context.filesDir, "plan.json")

    @Volatile
    private var listening = false
    private var stream: Thread? = null

    /**
     * A batch to play.
     *
     * The viewport goes with it because whether one photograph can fill this screen is a question
     * about this screen, and because "the margin looks wrong on the television" has several possible
     * causes with different fixes. A native renderer draws in device pixels, so it says so and
     * reports a ratio of one rather than inventing a CSS pixel it does not have.
     */
    fun plan(width: Int, height: Int, count: Int, onDone: (Plan?) -> Unit) {
        pool.execute {
            val path = "/api/next?n=$count&device=${Uri.encode(device)}" +
                "&vw=$width&vh=$height&dpr=1"
            var body = get(path)
            if (body != null) {
                lastPlan.writeText(body)
            } else {
                // The brain is on a server that gets rebooted. A screen that has been running all
                // evening should go on showing the evening's photographs rather than an error.
                body = runCatching { lastPlan.takeIf { it.exists() }?.readText() }.getOrNull()
                if (body != null) Log.i(TAG, "brain unreachable: playing the last plan from disk")
            }
            val plan = body?.let { runCatching { Plan.from(JSONObject(it), base) }.getOrNull() }
            main.post { onDone(plan?.takeIf { it.slots.isNotEmpty() }) }
        }
    }

    /** Presentation, on its own, for when the brain says it has changed. */
    fun frameSettings(onDone: (FrameSettings?) -> Unit) {
        pool.execute {
            val settings = get("/api/frame")
                ?.let { runCatching { FrameSettings.from(JSONObject(it)) }.getOrNull() }
            main.post { onDone(settings) }
        }
    }

    /**
     * What actually went on the wall.
     *
     * History records what was displayed, not what was planned — the brain used to write a whole
     * batch down as it handed it over, which counted forty photographs whether or not anybody saw
     * them, and a restart then burned an evening's worth in a second.
     */
    fun shown(assetId: String, source: String) {
        post("/api/shown", JSONObject().put("device", device)
            .put("asset_id", assetId).put("source", source))
    }

    fun verdict(assetId: String, verdict: String) {
        post("/api/verdict", JSONObject().put("device", device)
            .put("asset_id", assetId).put("verdict", verdict))
    }

    /**
     * Change notifications, for as long as the renderer is running.
     *
     * Without this a screen learns of a settings change only when it asks for its next batch, which
     * at a forty-five-second dwell is half an hour away — long enough that somebody adjusting a
     * caption would reasonably conclude it was broken.
     *
     * Names arrive on the main thread. Payloads are ignored: everything this renderer cares about
     * is small enough to re-read, and the one event that carries data — entity values — belongs to
     * widgets it does not draw.
     */
    fun listen(onEvent: (String) -> Unit) {
        if (listening) return
        listening = true
        stream = Thread {
            while (listening) {
                try {
                    read(onEvent)
                } catch (e: Exception) {
                    Log.d(TAG, "event stream: ${e.message}")
                }
                // The same five seconds the brain asks browsers to wait, so a restarting brain is
                // not met by every screen in the house at once.
                if (listening) Thread.sleep(5_000)
            }
        }.apply { isDaemon = true; start() }
    }

    private fun read(onEvent: (String) -> Unit) {
        val connection = URL(base + "/api/events").openConnection() as HttpURLConnection
        connection.connectTimeout = 6_000
        // Comfortably past the brain's own twenty-five-second keepalive, so silence is a dead
        // connection rather than a quiet house.
        connection.readTimeout = 60_000
        connection.setRequestProperty("Accept", "text/event-stream")
        try {
            if (connection.responseCode != HttpURLConnection.HTTP_OK) return
            connection.inputStream.bufferedReader().use { reader: BufferedReader ->
                while (listening) {
                    val line = reader.readLine() ?: return
                    if (line.startsWith("event:")) {
                        val name = line.removePrefix("event:").trim()
                        main.post { if (listening) onEvent(name) }
                    }
                }
            }
        } finally {
            connection.disconnect()
        }
    }

    fun shutdown() {
        listening = false
        stream?.interrupt()
        stream = null
        pool.shutdownNow()
    }

    private fun get(path: String): String? {
        val connection = URL(base + path).openConnection() as HttpURLConnection
        return try {
            connection.connectTimeout = 6_000
            connection.readTimeout = 20_000
            if (connection.responseCode != HttpURLConnection.HTTP_OK) null
            else connection.inputStream.bufferedReader().use { it.readText() }
        } catch (e: Exception) {
            Log.d(TAG, "GET $path: ${e.message}")
            null
        } finally {
            connection.disconnect()
        }
    }

    /**
     * Fire and forget. There is nothing to show on a photo frame when one of these fails, and
     * nothing anybody could do about it from a sofa.
     */
    private fun post(path: String, body: JSONObject) {
        pool.execute {
            val connection = URL(base + path).openConnection() as HttpURLConnection
            try {
                connection.requestMethod = "POST"
                connection.connectTimeout = 6_000
                connection.readTimeout = 10_000
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json")
                connection.outputStream.use { it.write(body.toString().toByteArray()) }
                connection.responseCode
            } catch (e: Exception) {
                Log.d(TAG, "POST $path: ${e.message}")
            } finally {
                connection.disconnect()
            }
        }
    }

    private companion object {
        const val TAG = "chromatrope"
    }
}
