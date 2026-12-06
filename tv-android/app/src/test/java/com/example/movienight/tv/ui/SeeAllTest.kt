package com.example.movienight.tv.ui

import com.example.movienight.tv.api.PosterRow
import com.example.movienight.tv.api.RowMore
import com.example.movienight.tv.api.WideRow
import com.example.movienight.tv.api.parseRows
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Home rows' See all: what the server's row says, where it goes, and the grid's pages. */
class SeeAllTest {
    private val card = """{"key":"movie:1","media_type":"movie","tmdb_id":1,"title":"A"}"""

    /** GET /api/v1/rows/{key} as the server answers it: a list row, a
     * Because you watched row and a TMDB row with more, an AI row and a
     * short library row without, and Continue watching. */
    private val answer = """{"rows":[
        {"id":"list:7","title":"Rainy Sunday","subtitle":"Your list","style":"poster","items":[$card],"more":{"key":"list:7","title":"Rainy Sunday"},"list_id":7,"group":"mine"},
        {"id":"because:movie:603","title":"Because you watched The Matrix","kicker":"Because you watched","items":[$card],"more":{"key":"recs:movie:603","title":"Because you watched The Matrix"}},
        {"id":"trending","title":"Trending","style":"poster","items":[$card],"more":{"key":"trending","title":"Trending"}},
        {"id":"ai","title":"Picked for you","style":"poster","items":[$card]},
        {"id":"recent","title":"Recently added","style":"poster","items":[$card],"list_id":null},
        {"id":"continue","title":"Up next","style":"landscape","items":[{"title":"Show","media_type":"tv","tmdb_id":5}]}
    ]}"""

    @Test fun theServersMoreAndListAreKept() {
        val rows = parseRows(answer)
        assertEquals(6, rows.size)
        val list = rows[0] as PosterRow
        assertEquals(RowMore("list:7", "Rainy Sunday"), list.more)
        assertEquals(7, list.listId)
        assertEquals(RowMore("recs:movie:603", "Because you watched The Matrix"), (rows[1] as PosterRow).more)
        assertNull((rows[1] as PosterRow).listId)
        assertNull((rows[3] as PosterRow).more)
        assertNull((rows[4] as PosterRow).listId)
        assertTrue(rows[5] is WideRow)
    }

    @Test fun aListRowOpensTheList() {
        val row = parseRows(answer)[0] as PosterRow
        assertEquals(Screen.Grid("list", "Rainy Sunday", 7), row.seeAll("for_you"))
    }

    @Test fun otherRowsOpenTheBrowseGridOnTheirTab() {
        val rows = parseRows(answer)
        assertEquals(Screen.Grid("browse", "Because you watched The Matrix", key = "recs:movie:603", tab = "movies"), (rows[1] as PosterRow).seeAll("movies"))
        assertEquals(Screen.Grid("browse", "Trending", key = "trending", tab = "shows"), (rows[2] as PosterRow).seeAll("shows"))
    }

    @Test fun noMoreNoSeeAll() {
        val rows = parseRows(answer)
        assertNull((rows[3] as PosterRow).seeAll("for_you")) // AI rows: never
        assertNull((rows[4] as PosterRow).seeAll("for_you"))
    }

    @Test fun aMoreWithoutATitleUsesTheRowsName() {
        val row = PosterRow("popular", "Popular", emptyList(), RowMore("popular"))
        assertEquals("Popular", row.seeAll("movies")!!.name)
    }

    @Test fun eachGridPagesThroughItsOwnAddress() {
        assertEquals("/api/v1/browse?key=recs%3Amovie%3A603&tab=movies&page=2",
            gridPath(Screen.Grid("browse", "B", key = "recs:movie:603", tab = "movies"), 2))
        assertEquals("/api/v1/lists/7?page=3", gridPath(Screen.Grid("list", "L", 7), 3))
        assertEquals("/api/v1/collection/watchlist?page=1", gridPath(Screen.Grid("watchlist", "Watchlist"), 1))
        assertEquals("/api/v1/requests?mine=true&page=1", gridPath(Screen.Grid("requests", "R"), 1))
        assertEquals("/api/v1/history?page=4", gridPath(Screen.Grid("history", "W"), 4))
    }

    /** Two See all grids of different rows are two places; the same row's is one. */
    @Test fun browseGridsAreToldApartByRowAndTab() {
        val a = Screen.Grid("browse", "Trending", key = "trending", tab = "movies")
        assertTrue(a.sameAs(a.copy(name = "Other name")))
        assertTrue(!a.sameAs(a.copy(key = "popular")))
        assertTrue(!a.sameAs(a.copy(tab = "shows")))
    }

    @Test fun aBrowseGridIsSavedAndComesBack() {
        val g = Screen.Grid("browse", "Trending", key = "trending", tab = "movies")
        val s = SavedNav(1L, "s", "u", "t", null, listOf(Entry(Screen.Main(Tab.Home)), Entry(g, Place(focus = "grid|movie:1", col = 45))))
        val back = SavedNav.decode(s.encode())!!.usable(1L, "s", "u", "t", null)!!
        assertEquals(g, back[1].screen)
    }
}
