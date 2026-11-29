package com.example.movienight.tv.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import androidx.tv.material3.DrawerValue
import androidx.tv.material3.ModalNavigationDrawer
import androidx.tv.material3.NavigationDrawerItem
import androidx.tv.material3.Text
import androidx.tv.material3.rememberDrawerState

/** Where a page under the rail starts its content: beside the closed rail. */
val RailInset = 104.dp

/**
 * The places, with the system's TV navigation drawer down the left (over
 * the page, which runs under it): icons
 * while the page has the focus, opening out with their names when the remote
 * moves onto it. OK on a name opens that place. Back on a page brings the
 * focus to the drawer; Back on the drawer leaves the app.
 */
@Composable
fun MainScreen(tab: Tab) {
    val nav = LocalNav.current
    val drawer = rememberDrawerState(DrawerValue.Closed)
    var railFocused by remember { mutableStateOf(false) }
    val items = remember { Tab.entries.associateWith { FocusRequester() } }
    BackHandler(enabled = !railFocused) { items.getValue(tab).requestFocus() }
    ModalNavigationDrawer(
        drawerState = drawer,
        drawerContent = {
            Column(
                Modifier.fillMaxHeight().padding(vertical = Tv.safeY, horizontal = 12.dp).selectableGroup()
                    .onFocusChanged { railFocused = it.hasFocus },
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Spacer(Modifier.height(30.dp))
                Tab.entries.forEach { t ->
                    NavigationDrawerItem(
                        selected = t == tab,
                        onClick = { if (t != tab) nav.tab(t) },
                        leadingContent = { Icon(t.icon, color = androidx.tv.material3.LocalContentColor.current, size = 22.dp) },
                        modifier = Modifier.focusRequester(items.getValue(t)).testTag("rail-${t.name.lowercase()}"),
                    ) { Text(t.label) }
                }
            }
        },
    ) {
        Box(Modifier.fillMaxSize()) {
            when (tab) {
                Tab.Home -> HomeScreen()
                Tab.Search -> SearchScreen()
                Tab.Movies -> DiscoverScreen("movie")
                Tab.Shows -> DiscoverScreen("tv")
                Tab.Lists -> ListsScreen()
                Tab.Profile -> ProfileScreen()
            }
        }
    }
}
