package com.example.movienight.tv

import kotlin.coroutines.cancellation.CancellationException

/**
 * runCatching for the app's work: the same Result, except that a coroutine
 * being cancelled is passed on, never caught. runCatching around a network
 * call in produceState or launch caught the cancellation that comes when the
 * screen leaves or its keys change (the next search word, the next title),
 * and wrote it into the screen as an error: "The coroutine scope left the
 * composition". A cancelled job must end quietly; only real failures become
 * a Result.failure.
 */
inline fun <T> attempt(block: () -> T): Result<T> =
    try {
        Result.success(block())
    } catch (e: CancellationException) {
        throw e
    } catch (e: Throwable) {
        Result.failure(e)
    }
