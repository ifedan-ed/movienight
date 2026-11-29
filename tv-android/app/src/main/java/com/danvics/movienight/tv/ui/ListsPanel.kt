package com.example.movienight.tv.ui

import com.example.movienight.tv.attempt
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Button
import androidx.tv.material3.ButtonDefaults
import androidx.tv.material3.Text
import com.example.movienight.tv.api.ApiError
import com.example.movienight.tv.api.Created
import com.example.movienight.tv.api.ListIn
import com.example.movienight.tv.api.ListItemIn
import com.example.movienight.tv.api.ListMembership
import com.example.movienight.tv.api.ListsForTitle
import com.example.movienight.tv.api.Ok
import kotlinx.coroutines.launch

/** The longest list name the server takes. */
const val LIST_NAME_MAX = 300

/** What is wrong with a new list's name, or null when it can be made. */
fun listNameProblem(name: String): String? = when {
    name.isBlank() -> "Type a name for the list"
    name.trim().length > LIST_NAME_MAX -> "At most $LIST_NAME_MAX characters"
    else -> null
}

/** The lists with list [id] marked in or out (the panel's check, at once,
 * before the server has answered; put back if it refuses). */
fun List<ListMembership>.marked(id: Int, inList: Boolean): List<ListMembership> = map { if (it.id == id) it.copy(inList = inList) else it }

/**
 * Add to list, as on the website (actions.js listsSheet): a panel on the
 * right with the person's own lists, a check on each that has the title;
 * OK on one adds the title or takes it out (POST /api/v1/lists/{id}/items,
 * DELETE .../items/{media}/{id}). New list makes one (POST /api/v1/lists)
 * and adds the title to it. Back closes the panel.
 */
@Composable
fun ListsPanel(media: String, tmdbId: Int, onClose: () -> Unit) {
    val api = LocalNav.current.api
    val scope = rememberCoroutineScope()
    var lists by remember { mutableStateOf<List<ListMembership>?>(null) }
    var note by remember { mutableStateOf<String?>(null) }
    var naming by remember { mutableStateOf(false) }
    var name by remember { mutableStateOf("") }
    val first = remember { FocusRequester() }
    val field = remember { FocusRequester() }
    val keyboard = androidx.compose.ui.platform.LocalSoftwareKeyboardController.current
    suspend fun load() {
        lists = try { api.get<ListsForTitle>("/api/v1/title/$media/$tmdbId/lists").lists } catch (e: ApiError) { note = e.message; emptyList() }
    }
    LaunchedEffect(Unit) { load() }
    LaunchedEffect(lists != null, naming) {
        if (lists != null) attempt { (if (naming) field else first).requestFocus() }
    }
    BackHandler { if (naming) naming = false else onClose() }

    val toggle: (ListMembership) -> Unit = { l ->
        val on = !l.inList
        lists = lists?.marked(l.id, on)
        scope.launch {
            try {
                if (on) api.post<Ok, ListItemIn>("/api/v1/lists/${l.id}/items", ListItemIn(media, tmdbId))
                else api.delete("/api/v1/lists/${l.id}/items/$media/$tmdbId")
                note = if (on) "Added to ${l.name}" else "Removed from ${l.name}"
            } catch (e: ApiError) {
                lists = lists?.marked(l.id, !on)
                note = e.message
            }
        }
    }
    val create: () -> Unit = create@{
        val problem = listNameProblem(name)
        if (problem != null) { note = problem; return@create }
        val n = name.trim()
        scope.launch {
            try {
                val made = api.post<Created, ListIn>("/api/v1/lists", ListIn(n))
                api.post<Ok, ListItemIn>("/api/v1/lists/${made.id}/items", ListItemIn(media, tmdbId))
                note = "Added to $n"
                naming = false
                name = ""
                load()
            } catch (e: ApiError) { note = e.message }
        }
    }

    Box(Modifier.fillMaxSize().background(Color(0x99000000))) {
        Column(
            Modifier.align(Alignment.CenterEnd).fillMaxHeight().width(420.dp).background(Color(0xF20B0D12))
                .padding(horizontal = 28.dp, vertical = Tv.safeY).testTag("lists-panel"),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text("Add to a list", color = Palette.text, fontSize = Tv.title, fontWeight = FontWeight.Black)
            note?.let { Text(it, color = Palette.text2, fontSize = Tv.small, modifier = Modifier.testTag("lists-note")) }
            if (naming) {
                TvField(name, { name = it; note = null }, "e.g. Rainy Sunday films", Modifier.focusRequester(field).fillMaxWidth(),
                    ime = ImeAction.Done, onIme = create, tag = "list-name", onBack = { keyboard?.hide(); naming = false })
                TvButton("Create and add", create, icon = "plus", accent = true, tag = "list-create")
                return@Column
            }
            PanelOption("New list", "plus", null, { naming = true }, Modifier.focusRequester(first), tag = "list-new")
            LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp), contentPadding = PaddingValues(bottom = 20.dp)) {
                items(lists.orEmpty(), key = { it.id }) { l ->
                    PanelOption(l.name, "lists", l.inList, { toggle(l) }, tag = "list-${l.id}")
                }
            }
            if (lists?.isEmpty() == true) Text("Make a list of your own to add titles.", color = Palette.text3, fontSize = Tv.small)
        }
    }
}

/** A line of the panel: an icon, the name, and a check when [on]. */
@Composable
private fun PanelOption(label: String, icon: String, on: Boolean?, onClick: () -> Unit, modifier: Modifier = Modifier, tag: String) {
    Button(
        onClick = onClick,
        modifier = modifier.fillMaxWidth().testTag(tag),
        shape = ButtonDefaults.shape(RoundedCornerShape(12.dp)),
        colors = ButtonDefaults.colors(
            containerColor = Color(0x14FFFFFF), contentColor = Palette.text,
            focusedContainerColor = Color.White, focusedContentColor = Color(0xFF0B0D12),
        ),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 10.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(icon, color = androidx.tv.material3.LocalContentColor.current, size = 20.dp)
            Spacer(Modifier.width(12.dp))
            Text(label, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, maxLines = 1, modifier = Modifier.weight(1f))
            if (on == true) Icon("check", color = Palette.accent, size = 20.dp, modifier = Modifier.testTag("$tag-in"))
        }
    }
}
