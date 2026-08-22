package io.chromatrope.tv.scene

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.os.Handler
import android.os.Looper
import android.util.Log
import android.util.LruCache
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest
import java.util.concurrent.Executors

/**
 * Photographs, from the brain or from the disk they were last written to.
 *
 * The disk half is not an optimisation, it is the degradation story. The NAS reboots, and a frame
 * holding a plan it cannot fetch the bytes for is a black screen with a good excuse. A screen that
 * has been running all evening has an evening's photographs on it, and it keeps playing them.
 *
 * Decode size is decided by the caller rather than by the file, because the pan decides it: a
 * portrait filling a 1080p television is enlarged two and a half times, and a bitmap decoded at
 * screen size would be panned through as a magnified blur. The caller knows how large the
 * photograph is about to be drawn; this only has to not throw away the pixels for it.
 */
class Images(
    context: Context,
    /** The screen's own credential. Photographs are behind it like everything else. */
    private val token: () -> String? = { null },
    private val limitBytes: Long = 192L * 1024 * 1024,
) {

    private val dir = File(context.cacheDir, "media").apply { mkdirs() }
    private val main = Handler(Looper.getMainLooper())
    private val pool = Executors.newFixedThreadPool(3) { r ->
        Thread(r, "chromatrope-images").apply { isDaemon = true }
    }

    /**
     * How much decoded photograph to keep beyond what is on screen.
     *
     * Only what is *not* being displayed is really in here — a bitmap an ImageView is holding stays
     * alive whether this cache keeps it or not — so this is entirely about how far back the
     * slideshow can step without fetching again. Six full-screen photographs is generous for that,
     * and a quarter of the heap on a device with a small one is the same restraint expressed the
     * other way round.
     *
     * The ceiling matters more than the fraction. Without one this is a share of whatever heap the
     * device happens to grant, which on a generous device is a hundred-odd megabytes of photographs
     * nobody is going to look at again — and the whole point of this renderer is the devices that
     * are not generous. It is not, on a Shield, the term that dominates resident memory: HWUI's own
     * texture cache is. See docs/adr/0001-rendering-engine.md for what was actually measured.
     */
    private val memory = object : LruCache<String, Bitmap>(
        (Runtime.getRuntime().maxMemory() / 4).coerceAtMost(64L * 1024 * 1024).toInt(),
    ) {
        override fun sizeOf(key: String, value: Bitmap) = value.byteCount
    }

    init {
        pool.execute { trim() }
    }

    /** A load in flight. Cancelling only suppresses the answer; the bytes are worth keeping. */
    class Handle internal constructor() {
        @Volatile
        internal var cancelled = false

        fun cancel() {
            cancelled = true
        }
    }

    /**
     * Fetches [url] and delivers a bitmap of at least [minW] × [minH], or null when there is
     * nothing to deliver — no network and nothing on disk. The callback runs on the main thread.
     */
    fun load(url: String, minW: Int, minH: Int, onDone: (Bitmap?) -> Unit): Handle {
        val handle = Handle()
        pool.execute {
            val bitmap = try {
                decode(url, minW, minH)
            } catch (e: Throwable) {
                // OutOfMemory included: a photograph that will not fit is a photograph to skip, not
                // a reason for the slideshow to stop.
                Log.w(TAG, "load $url", e)
                null
            }
            if (!handle.cancelled) main.post { if (!handle.cancelled) onDone(bitmap) }
        }
        return handle
    }

    /** Warms the next photograph, so a cross-fade never waits on the network. */
    fun prefetch(url: String, minW: Int, minH: Int) {
        pool.execute {
            try {
                decode(url, minW, minH)
            } catch (e: Throwable) {
                Log.d(TAG, "prefetch $url", e)
            }
        }
    }

    fun shutdown() {
        pool.shutdownNow()
        memory.evictAll()
    }

    private fun decode(url: String, minW: Int, minH: Int): Bitmap? {
        val file = fetch(url) ?: return null

        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(file.path, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) {
            // Not an image: a truncated download, or an error page with a 200 on it. Throw it away
            // rather than serve it from the cache forever.
            file.delete()
            return null
        }

        val sample = sampleFor(bounds.outWidth, bounds.outHeight, minW, minH)
        val key = "$url@$sample"
        memory.get(key)?.let { return it }

        val opts = BitmapFactory.Options().apply {
            inSampleSize = sample
            inPreferredConfig = Bitmap.Config.ARGB_8888
        }
        val bitmap = BitmapFactory.decodeFile(file.path, opts) ?: return null
        memory.put(key, bitmap)
        return bitmap
    }

    /**
     * The largest power-of-two reduction that still leaves the photograph as large as it is about
     * to be drawn. Halving once too often is not a subtle loss on a wall-sized image.
     */
    private fun sampleFor(srcW: Int, srcH: Int, minW: Int, minH: Int): Int {
        if (minW <= 0 || minH <= 0) return 1
        var sample = 1
        while (srcW / (sample * 2) >= minW && srcH / (sample * 2) >= minH) sample *= 2
        return sample
    }

    /** The cached file for a URL, downloading it if this is the first time. */
    private fun fetch(url: String): File? {
        val file = File(dir, name(url))
        if (file.exists() && file.length() > 0) {
            // Keeps the eviction order honest: a photograph the slideshow keeps coming back to is
            // not the one to throw away when the cache fills.
            file.setLastModified(System.currentTimeMillis())
            return file
        }

        val partial = File(dir, name(url) + ".part")
        val connection = URL(url).openConnection() as HttpURLConnection
        try {
            connection.connectTimeout = 6_000
            connection.readTimeout = 20_000
            token()?.let { connection.setRequestProperty("Authorization", "Bearer $it") }
            if (connection.responseCode != HttpURLConnection.HTTP_OK) return null
            connection.inputStream.use { input ->
                partial.outputStream().use { output -> input.copyTo(output, 32 * 1024) }
            }
        } catch (e: Exception) {
            Log.d(TAG, "fetch $url: ${e.message}")
            partial.delete()
            return null
        } finally {
            connection.disconnect()
        }

        // Renamed only once it is whole: a half-written file that stayed would be a permanent
        // corruption of the one cache that has to work when nothing else does.
        if (!partial.renameTo(file)) {
            partial.delete()
            return null
        }
        return file
    }

    /** Keeps the cache to its limit, oldest first. Runs once at startup; nothing else writes much. */
    private fun trim() {
        val files = dir.listFiles() ?: return
        var total = files.sumOf { it.length() }
        if (total <= limitBytes) return
        for (file in files.sortedBy { it.lastModified() }) {
            if (total <= limitBytes * 8 / 10) break
            total -= file.length()
            file.delete()
        }
    }

    private fun name(url: String): String {
        val digest = MessageDigest.getInstance("SHA-1").digest(url.toByteArray())
        return digest.joinToString("") { "%02x".format(it) }
    }

    private companion object {
        const val TAG = "chromatrope"
    }
}
