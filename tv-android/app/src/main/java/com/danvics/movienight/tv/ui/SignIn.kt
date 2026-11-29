package com.example.movienight.tv.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreInterceptKeyBeforeSoftKeyboard
import androidx.compose.ui.input.key.type
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.Text
import com.example.movienight.tv.api.Api
import com.example.movienight.tv.api.ApiError
import com.example.movienight.tv.api.AppToken
import com.example.movienight.tv.api.PairPoll
import com.example.movienight.tv.api.PairStart
import com.example.movienight.tv.api.Session
import com.example.movienight.tv.api.readJson
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private enum class Step { Address, Code, Password }

/**
 * Signing a TV in, as the TV apps of streaming services do: the server's
 * address once, then a code to enter on a phone (Profile → Sign in a TV)
 * or on the website (/link, which the QR code opens), and the TV is signed
 * in by itself. A username and password are the way for someone with no
 * phone at hand.
 */
@Composable
fun SignInScreen(session: Session, api: Api) {
    var step by remember { mutableStateOf(if (session.server.isEmpty()) Step.Address else Step.Code) }
    Box(Modifier.fillMaxSize().background(Palette.bg).padding(horizontal = Tv.safeX, vertical = Tv.safeY)) {
        when (step) {
            Step.Address -> AddressStep(session) { step = Step.Code }
            Step.Code -> CodeStep(session, api, onPassword = { step = Step.Password }, onAddress = { step = Step.Address })
            Step.Password -> PasswordStep(session, api, onBack = { step = Step.Code })
        }
    }
}

/** A text box for the remote: a ring when it has the focus; OK opens the TV's keyboard. */
@OptIn(androidx.compose.ui.ExperimentalComposeUiApi::class)
@Composable
fun TvField(
    value: String,
    onValue: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    password: Boolean = false,
    keyboard: KeyboardType = KeyboardType.Text,
    ime: ImeAction = ImeAction.Done,
    onIme: () -> Unit = {},
    tag: String? = null,
    onBack: (() -> Unit)? = null,
) {
    var focused by remember { mutableStateOf(false) }
    BasicTextField(
        value = value,
        onValueChange = onValue,
        singleLine = true,
        textStyle = TextStyle(color = Palette.text, fontSize = 20.sp),
        cursorBrush = SolidColor(Palette.accent),
        visualTransformation = if (password) PasswordVisualTransformation() else VisualTransformation.None,
        keyboardOptions = KeyboardOptions(keyboardType = keyboard, imeAction = ime, autoCorrectEnabled = false),
        keyboardActions = KeyboardActions(onAny = { onIme() }),
        modifier = modifier
            .width(520.dp)
            .onFocusChanged { focused = it.isFocused }
            // Back on a focused text box goes to the keyboard first, which
            // dropped the focus and left the remote nothing to move: with
            // onBack the page's own Back runs instead (on the key's release).
            .then(if (onBack == null) Modifier else Modifier.onPreInterceptKeyBeforeSoftKeyboard { e ->
                if (e.key != Key.Back) return@onPreInterceptKeyBeforeSoftKeyboard false
                if (e.type == KeyEventType.KeyUp) onBack()
                true
            })
            .then(if (tag != null) Modifier.testTag(tag) else Modifier),
        decorationBox = { inner ->
            Box(
                Modifier
                    .background(Palette.surface, RoundedCornerShape(26.dp))
                    .border(2.dp, if (focused) Color.White else Palette.line, RoundedCornerShape(26.dp))
                    .padding(horizontal = 22.dp, vertical = 14.dp),
            ) {
                if (value.isEmpty()) Text(placeholder, color = Palette.text3, fontSize = 20.sp)
                inner()
            }
        },
    )
}

@Composable
private fun AddressStep(session: Session, onDone: () -> Unit) {
    var address by remember { mutableStateOf(session.server.removePrefix("https://")) }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    var problem by remember { mutableStateOf<String?>(null) }
    val go = {
        problem = Session.problem(address)
        if (problem == null) { session.useServer(Session.normalize(address)); onDone() }
    }
    Column(Modifier.padding(top = 60.dp), verticalArrangement = Arrangement.spacedBy(18.dp)) {
        Text("Movie Night", color = Palette.text, fontSize = Tv.hero, fontWeight = FontWeight.Black)
        Text("Movie Night address", color = Palette.text2, fontSize = Tv.row)
        TvField(address, { address = it.trim(); problem = null }, "movienight.example.com", Modifier.focusRequester(focus),
            keyboard = KeyboardType.Uri, ime = ImeAction.Go, onIme = go, tag = "tv-address")
        problem?.let { Text(it, color = Palette.danger, fontSize = Tv.body, modifier = Modifier.testTag("address-problem")) }
        TvButton("Next", go, accent = true, tag = "address-next")
    }
}

@Composable
private fun CodeStep(session: Session, api: Api, onPassword: () -> Unit, onAddress: () -> Unit) {
    val context = LocalContext.current
    var code by remember { mutableStateOf<PairStart?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    // A new code when the last one ran out (the server says 410).
    var round by remember { mutableIntStateOf(0) }
    LaunchedEffect(round, session.server) {
        error = null
        code = null
        // The account this TV was on before (kept through a sign-out): its
        // grown-ups' phones are told this TV wants in, with the code, so a
        // tap there signs it in again. The code works as ever without it.
        val body = buildJsonObject {
            put("device", Api.deviceName(context))
            if (session.user.isNotBlank()) put("user", session.user)
        }.toString()
        val start = try {
            readJson<PairStart>(api.open("POST", session.server, "/api/v1/app/pair", body))
        } catch (e: ApiError) {
            error = if (e.status == 0) "Movie Night at ${session.server.removePrefix("https://")} doesn't answer." else e.message
            return@LaunchedEffect
        }
        code = start
        val pollBody = buildJsonObject { put("poll", start.poll) }.toString()
        while (true) {
            delay(start.interval.coerceAtLeast(2) * 1000L)
            try {
                val p = readJson<PairPoll>(api.open("POST", session.server, "/api/v1/app/pair/poll", pollBody))
                if (p.status == "ok" && p.token != null) {
                    session.signIn(session.server, p.token, p.user ?: "", p.deviceId)
                    return@LaunchedEffect
                }
            } catch (e: ApiError) {
                if (e.status == 410) { round++; return@LaunchedEffect }
                // A dropped connection: ask again next time round.
            }
        }
    }
    val first = remember { FocusRequester() }
    LaunchedEffect(Unit) { first.requestFocus() }
    Row(Modifier.fillMaxSize(), horizontalArrangement = Arrangement.spacedBy(60.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.width(470.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            Text("Sign in with a code", color = Palette.text, fontSize = Tv.hero, fontWeight = FontWeight.Black)
            Text("On your phone: Movie Night → Profile → Sign in a TV. Or open ${session.server.removePrefix("https://")}/link.",
                color = Palette.text2, fontSize = Tv.body)
            val c = code
            if (c != null) {
                Text(c.code, color = Palette.accent, fontSize = 54.sp, fontWeight = FontWeight.Black, letterSpacing = 4.sp,
                    modifier = Modifier.testTag("tv-code"))
            } else if (error != null) {
                Text(error!!, color = Palette.danger, fontSize = Tv.body)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.padding(top = 14.dp)) {
                TvButton("Use a password", onPassword, Modifier.focusRequester(first), icon = "user", tag = "account-password")
                TvButton("Change address", onAddress, tag = "change-address")
                if (error != null) TvButton("Try again", { round++ })
            }
        }
        code?.let { c ->
            val link = "${session.server.trimEnd('/')}/link?code=${c.code.replace("-", "")}"
            Qr(link, Modifier.size(260.dp))
        }
    }
}

/** A QR code (error correction M, with its quiet zone) on white. */
@Composable
private fun Qr(text: String, modifier: Modifier) {
    val matrix = remember(text) {
        QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, 0, 0, mapOf(EncodeHintType.MARGIN to 4,
            EncodeHintType.ERROR_CORRECTION to com.google.zxing.qrcode.decoder.ErrorCorrectionLevel.M))
    }
    Canvas(modifier.background(Color.White, RoundedCornerShape(12.dp))) {
        val n = matrix.width
        val cell = size.minDimension / n
        for (y in 0 until n) for (x in 0 until n) {
            if (matrix[x, y]) drawRect(Color.Black, Offset(x * cell, y * cell), Size(cell + 0.5f, cell + 0.5f))
        }
    }
}

@Composable
private fun PasswordStep(session: Session, api: Api, onBack: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var user by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    val userFocus = remember { FocusRequester() }
    val passFocus = remember { FocusRequester() }
    LaunchedEffect(Unit) { userFocus.requestFocus() }
    androidx.activity.compose.BackHandler { onBack() }
    val submit: () -> Unit = {
        if (!busy && user.isNotBlank() && password.isNotEmpty()) {
            busy = true
            scope.launch {
                try {
                    val body = buildJsonObject { put("username", user.trim()); put("password", password); put("device", Api.deviceName(context)) }.toString()
                    val t = readJson<AppToken>(api.open("POST", session.server, "/api/v1/auth/password", body))
                    session.signIn(session.server, t.token, t.user, t.deviceId)
                } catch (e: ApiError) {
                    error = e.message
                }
                busy = false
            }
        }
    }
    // Fields at the top: the TV's keyboard covers the bottom half.
    Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
        Text("Sign in with a password", color = Palette.text, fontSize = Tv.title, fontWeight = FontWeight.Black)
        TvField(user, { user = it }, "Username", Modifier.focusRequester(userFocus), ime = ImeAction.Next,
            onIme = { passFocus.requestFocus() }, tag = "tv-username")
        TvField(password, { password = it }, "Password", Modifier.focusRequester(passFocus), password = true,
            keyboard = KeyboardType.Password, onIme = submit, tag = "tv-password")
        if (error != null) Text(error!!, color = Palette.danger, fontSize = Tv.body)
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            TvButton(if (busy) "Signing in…" else "Sign in", submit, accent = true, tag = "password-submit")
            TvButton("Back", onBack)
        }
    }
}
