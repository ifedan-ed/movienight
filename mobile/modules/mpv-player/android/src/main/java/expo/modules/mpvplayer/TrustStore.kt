package expo.modules.mpvplayer

import android.content.Context
import android.util.Base64
import android.util.Log
import java.io.File
import java.security.KeyStore

// mpv's TLS (mbedtls inside libmpv) reads trusted roots from one PEM file,
// while Android keeps them in its own store. This writes the phone's store,
// system and user-added certificates alike, to one file in the cache.
// Written once per app process: certificates added later count from the
// next start.
internal object TrustStore {
  private const val TAG = "MpvTrustStore"
  private var written: File? = null

  @Synchronized
  fun caFile(context: Context): File? {
    written?.let { return it }
    return try {
      val store = KeyStore.getInstance("AndroidCAStore").apply { load(null) }
      val pem = StringBuilder()
      for (alias in store.aliases()) {
        val cert = store.getCertificate(alias) ?: continue
        pem.append("-----BEGIN CERTIFICATE-----\n")
        pem.append(Base64.encodeToString(cert.encoded, Base64.DEFAULT))
        pem.append("-----END CERTIFICATE-----\n")
      }
      val file = File(context.cacheDir, "mpv-ca.pem")
      file.writeText(pem.toString())
      written = file
      file
    } catch (e: Exception) {
      // Without a CA file mpv would fail every HTTPS stream; say so in the
      // log and let the stream's own error reach the screen.
      Log.e(TAG, "could not read the Android trust store", e)
      null
    }
  }
}
