package io.chromatrope.tv.scene

import android.content.Context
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
 * The whole surface is a handful of requests and a stream. There is no Immich here, no Home
 * Assistant, no credentials of anybody else's: a television in a living room talks to one host and
 * nothing else, which is what lets it be treated as untrusted.
 *
 * The one thing it does hold is its own: a token the brain issued to this screen when an
 * administrator let it in. Revoking it stops this screen and nothing else. See
 * docs/authorisation.md.
 */
class Brain(
    context: Context,
    private val base: String,
    /** Re-read on every request, so being let in takes effect without rebuilding anything. */
    private val token: () -> String?,
) {

    private val main = Handler(Looper.getMainLooper())
    private val pool = Executors.newFixedThreadPool(2) { r ->
        Thread(r, "chromatrope-brain").apply { isDaemon = true }
    }

    /**
     * An answer, or the two ways there was not one.
     *
     * Refused and unreachable are different problems with different remedies: one is fixed by
     * somebody approving this screen, the other by waiting. A client that cannot tell them apart
     * either nags an administrator about a rebooting NAS or sits silently unpaired forever.
     */
    class Reply<T>(val value: T?, val refused: Boolean = false)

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
     * about this screen, and because "the margin looks wrong on the television" has several
     * possible causes with different fixes. A native renderer draws in device pixels, so it says so
     * and reports a ratio of one rather than inventing a CSS pixel it does not have.
     */
    fun plan(width: Int, height: Int, count: Int, onDone: (Reply<Plan>) -> Unit) {
        pool.execute {
            // Which screen this is comes from the token rather than from a name in the URL: a
            // screen that can call itself anything can call itself the living room.
            val fetched = get("/api/next?n=$count&vw=$width&vh=$height&dpr=1")
            if (fetched.refused) {
                main.post { onDone(Reply(null, refused = true)) }
                return@execute
            }

            var body = fetched.value
            if (body != null) {
                lastPlan.writeText(body)
            } else {
                // The brain is on a server that gets rebooted. A screen that has been running all
                // evening should go on showing the evening's photographs rather than an error.
                body = runCatching { lastPlan.takeIf { it.exists() }?.readText() }.getOrNull()
                if (body != null) Log.i(TAG, "brain unreachable: playing the last plan from disk")
            }
            val plan = body?.let { runCatching { Plan.from(JSONObject(it), base) }.getOrNull() }
            main.post { onDone(Reply(plan?.takeIf { it.slots.isNotEmpty() })) }
        }
    }

    /** Presentation, on its own, for when the brain says it has changed. */
    fun frameSettings(onDone: (FrameSettings?) -> Unit) {
        pool.execute {
            val settings = get("/api/frame").value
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
        post("/api/shown", JSONObject().put("asset_id", assetId).put("source", source))
    }

    fun verdict(assetId: String, verdict: String) {
        post("/api/verdict", JSONObject().put("asset_id", assetId).put("verdict", verdict))
    }

    // ---- being let in ------------------------------------------------------

    /** What a screen shows while it waits, and what it polls with. */
    class Request(val code: String, val deviceCode: String, val intervalMs: Long, val lifeMs: Long)

    /** Asks to be let in. The code comes back to be put on the wall for somebody to read. */
    fun requestPairing(name: String, onDone: (Request?) -> Unit) {
        pool.execute {
            val body = post("/api/pair/start", JSONObject().put("name", name), wait = true)
            val asked = body?.let {
                runCatching {
                    val o = JSONObject(it)
                    Request(
                        code = o.getString("code"),
                        deviceCode = o.getString("device_code"),
                        intervalMs = o.optLong("interval", 3) * 1000,
                        lifeMs = o.optLong("expires_in", 600) * 1000,
                    )
                }.getOrNull()
            }
            main.post { onDone(asked) }
        }
    }

    /**
     * Asks whether it has been let in yet. Answers with the token exactly once — a second poll
     * with the same device code finds nothing, because a token that stays collectable is a token
     * somebody else can collect.
     */
    fun collectPairing(deviceCode: String, onDone: (Reply<String>) -> Unit) {
        pool.execute {
            val body = post("/api/pair/poll",
                JSONObject().put("device_code", deviceCode), wait = true)
            if (body == null) {
                // Gone, or the brain went away. Either way: ask for a fresh code.
                main.post { onDone(Reply(null, refused = true)) }
                return@execute
            }
            val token = runCatching {
                val o = JSONObject(body)
                if (o.optString("status") == "approved") o.optString("token") else null
            }.getOrNull()
            main.post { onDone(Reply(token)) }
        }
    }

    // ---- change notifications ----------------------------------------------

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
        val connection = open("/api/events")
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

    // ---- the wire ----------------------------------------------------------

    private fun open(path: String): HttpURLConnection {
        val connection = URL(base + path).openConnection() as HttpURLConnection
        connection.connectTimeout = 6_000
        connection.readTimeout = 20_000
        token()?.let { connection.setRequestProperty("Authorization", "Bearer $it") }
        return connection
    }

    private fun get(path: String): Reply<String> {
        val connection = open(path)
        return try {
            when (connection.responseCode) {
                HttpURLConnection.HTTP_OK ->
                    Reply(connection.inputStream.bufferedReader().use { it.readText() })
                HttpURLConnection.HTTP_UNAUTHORIZED -> Reply(null, refused = true)
                else -> Reply(null)
            }
        } catch (e: Exception) {
            Log.d(TAG, "GET $path: ${e.message}")
            Reply(null)
        } finally {
            connection.disconnect()
        }
    }

    /**
     * Sends something. Fire and forget unless [wait] is set: there is nothing to show on a photo
     * frame when a report fails, and nothing anybody could do about it from a sofa — but the
     * pairing handshake is a conversation and needs its answers.
     */
    private fun post(path: String, body: JSONObject, wait: Boolean = false): String? {
        if (!wait) {
            pool.execute { send(path, body) }
            return null
        }
        return send(path, body)
    }

    private fun send(path: String, body: JSONObject): String? {
        val connection = open(path)
        return try {
            connection.requestMethod = "POST"
            connection.doOutput = true
            connection.setRequestProperty("Content-Type", "application/json")
            connection.outputStream.use { it.write(body.toString().toByteArray()) }
            if (connection.responseCode != HttpURLConnection.HTTP_OK) null
            else connection.inputStream.bufferedReader().use { it.readText() }
        } catch (e: Exception) {
            Log.d(TAG, "POST $path: ${e.message}")
            null
        } finally {
            connection.disconnect()
        }
    }

    private companion object {
        const val TAG = "chromatrope"
    }
}
